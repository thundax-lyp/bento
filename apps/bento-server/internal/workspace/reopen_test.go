package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

type reopenFunc func(context.Context, environment.ReopenTarget) (environment.Observation, error)

func (f reopenFunc) Reopen(ctx context.Context, target environment.ReopenTarget) (environment.Observation, error) {
	return f(ctx, target)
}

func TestReopenReservesAndPublishesOriginalVolume(t *testing.T) {
	for _, kind := range []string{"stop", "release"} {
		t.Run(kind, func(t *testing.T) {
			db := workspaceTestDB(t)
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := db.Exec(query, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec(Schema)
			exec(`INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target)
 VALUES ('member','work','initial-open','alloc','v1','original','old-pod','old-version','http://old')`)
			s := Service{DB: db}
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			acceptedInitial, err := s.acceptOpen(ctx, "member", "initial-key")
			if err != nil || acceptedInitial.ID != "initial-open" {
				t.Fatalf("initial open key was not recorded: %+v, %v", acceptedInitial, err)
			}
			if _, err := s.close(ctx, "member", "work", "initial-key", kind); !errors.Is(err, errClosingConflict) {
				t.Fatalf("same key was reused for a different operation: %v", err)
			}
			mux := http.NewServeMux()
			s.Register(mux, func(r *http.Request) (auth.Session, error) {
				return auth.Session{MemberID: r.Header.Get("X-Identity")}, nil
			})
			request := func(method, path, who, key string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, "https://portal.example"+path, nil)
				r.Header.Set("X-Identity", who)
				r.Header.Set("Idempotency-Key", key)
				r.Header.Set("Origin", "https://portal.example")
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, r)
				return w
			}
			const summaryPath = "/api/v1/workspaces/default"
			const openPath = summaryPath + "/open"
			var closed operation
			assertClosed := func(state string) {
				t.Helper()
				res := request("GET", summaryPath, "member", "")
				var got summary
				if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &got) != nil ||
					got.WorkspaceID != "work" || got.WorkspaceState != "available" || got.EnvironmentState != state ||
					got.CloseKind != kind || got.AppURL != "" ||
					(state == "closing" && got.CloseOperationID != closed.ID) || (state == "released" && got.CloseOperationID != "") {
					t.Fatalf("unexpected Workspace summary for %s: %d %s", state, res.Code, res.Body)
				}
			}
			response := request("POST", "/api/v1/workspaces/work/"+kind, "member", "close-key")
			if response.Code != 202 || json.Unmarshal(response.Body.Bytes(), &closed) != nil ||
				closed.Kind != kind || closed.ID == "" || closed.Status != "accepted" ||
				response.Header().Get("Location") != "/api/v1/operations/"+closed.ID {
				t.Fatalf("unexpected close receipt: %d %s", response.Code, response.Body)
			}
			assertClosed("closing")
			if got := request("POST", openPath, "member", "new").Code; got != 409 {
				t.Fatalf("open before release returned %d", got)
			}
			if err := s.advanceClose(ctx, stopFunc(func(context.Context, environment.StopTarget) (environment.StopState, error) {
				return environment.StopReleased, nil
			}), time.Second); err != nil {
				t.Fatal(err)
			}
			assertClosed("released")
			response = request("GET", response.Header().Get("Location"), "member", "")
			var completed operation
			if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &completed) != nil ||
				completed.ID != closed.ID || completed.Kind != kind || completed.Status != "succeeded" {
				t.Fatalf("unexpected close readback: %d %s", response.Code, response.Body)
			}
			initialReplay := request("POST", openPath, "member", "initial-key")
			if initialReplay.Code != 202 || initialReplay.Header().Get("Location") != "/api/v1/operations/initial-open" {
				t.Fatal("a late first-open retry created a reopen")
			}
			if request("POST", openPath, "member", "close-key").Code != 409 {
				t.Fatal("open accepted a key already used for stop/release")
			}
			if _, ready := s.Ready(ctx, "member", "work"); ready {
				t.Fatal("old first-open retry reopened access")
			}
			results := make(chan *httptest.ResponseRecorder, 2)
			for range 2 {
				go func() { results <- request("POST", openPath, "member", "new") }()
			}
			first, second := <-results, <-results
			location := first.Header().Get("Location")
			var reserved operation
			if first.Code != 202 || second.Code != 202 || location == "" ||
				location != second.Header().Get("Location") || first.Body.String() != second.Body.String() ||
				json.Unmarshal(first.Body.Bytes(), &reserved) != nil || reserved.Kind != "open" || reserved.ID == closed.ID {
				t.Fatalf("did not reuse one reservation: %d %s, %d %s", first.Code, first.Body, second.Code, second.Body)
			}
			if request("POST", openPath, "member", "other").Code != 409 ||
				request("GET", location, "unrelated", "").Code != 404 {
				t.Fatal("accepted a competing reservation or leaked the operation")
			}
			var saved environment.ReopenTarget
			run := func(fn reopenFunc) {
				t.Helper()
				exec("UPDATE workspace_reopen_operation SET next_attempt_at = now() WHERE operation_id = $1", reserved.ID)
				if err := s.advanceReopen(ctx, fn, 200*time.Millisecond); err != nil {
					t.Fatal(err)
				}
			}
			valid := func(target environment.ReopenTarget) environment.Observation {
				t.Helper()
				if target.OperationID != reserved.ID || target.Generation == "" || target.Released.OperationID != closed.ID ||
					target.Released.Volume != "original" || target.Released.Instance != "old-pod" || target.Released.BindingVersion != "old-version" {
					t.Fatalf("invalid reservation target: %+v", target)
				}
				if saved.OperationID != "" && saved != target {
					t.Fatal("retry changed the write reservation")
				}
				saved = target
				return environment.Observation{
					Allocation: target.Released.Allocation, Volume: "original", MountedVolume: "original", DSHReady: true,
					Binding: environment.Binding{Instance: "new-pod", Version: "new-version", Target: "http://new",
						AppURL: "https://work.example", LaunchToken: "token"},
				}
			}
			stillClosed := func() {
				t.Helper()
				current, err := s.lifecycleOperation(ctx, "member", reserved.ID)
				if err != nil || current.Status != "pending_confirmation" {
					t.Fatalf("unconfirmed operation advanced: %+v %v", current, err)
				}
				if _, ready := s.Ready(ctx, "member", "work"); ready {
					t.Fatal("unconfirmed generation became accessible")
				}
			}
			run(func(_ context.Context, target environment.ReopenTarget) (environment.Observation, error) {
				return valid(target), errors.New("unknown outcome")
			})
			stillClosed()
			run(func(_ context.Context, target environment.ReopenTarget) (environment.Observation, error) {
				got := valid(target)
				got.Volume, got.MountedVolume = "wrong", "wrong"
				return got, nil
			})
			stillClosed()
			run(func(ctx context.Context, target environment.ReopenTarget) (environment.Observation, error) {
				<-ctx.Done()
				return valid(target), nil
			})
			stillClosed()
			run(func(_ context.Context, target environment.ReopenTarget) (environment.Observation, error) {
				exec("UPDATE default_workspace SET instance = 'changed' WHERE workspace_id = 'work'")
				return valid(target), nil
			})
			stillClosed()
			exec("UPDATE default_workspace SET instance = 'old-pod' WHERE workspace_id = 'work'")
			run(func(_ context.Context, target environment.ReopenTarget) (environment.Observation, error) {
				return valid(target), nil
			})
			got, err := s.load(ctx, "member")
			finished, opErr := s.lifecycleOperation(ctx, "member", reserved.ID)
			if err != nil || opErr != nil || !got.reopened || got.released || got.closing || got.closeKind != "" || got.volume.String != "original" ||
				got.instance.String != "new-pod" || got.version.String != "new-version" || finished.Status != "succeeded" {
				t.Fatalf("new binding was not atomically published: %+v / %+v, %v / %v", got, finished, err, opErr)
			}
			// Exercise the actual portal summary with the same volume and
			// newly published instance. Do not infer file contents from readiness.
			observed := valid(saved)
			s.Provider = releaseOnlyProvider{&openTestProvider{visible: true, bindings: map[environment.Allocation]environment.Observation{observed.Allocation: observed}}}
			mux = http.NewServeMux()
			s.Register(mux, func(*http.Request) (auth.Session, error) { return auth.Session{MemberID: "member"}, nil })
			res := request("GET", summaryPath, "member", "")
			var recovered summary
			if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &recovered) != nil || recovered.BindingRecovery != "reopened" {
				t.Fatalf("missing recovery result: %d %s", res.Code, res.Body)
			}
			if request("POST", openPath, "member", "new").Header().Get("Location") != location {
				t.Fatal("retry after completion did not return the original reopen")
			}
		})
	}
}
