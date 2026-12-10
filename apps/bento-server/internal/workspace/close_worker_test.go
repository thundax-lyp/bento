package workspace

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

type stopFunc func(context.Context, environment.StopTarget) (environment.StopState, error)

func (f stopFunc) Stop(ctx context.Context, target environment.StopTarget) (environment.StopState, error) {
	return f(ctx, target)
}

func TestAdvanceCloseUsesOriginalBinding(t *testing.T) {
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
 VALUES ('alice','work','open-op','alloc','v1','volume','pod','version','target')`)
	s := Service{DB: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	accepted, err := s.close(ctx, "alice", "work", "stop-key", "stop")
	if err != nil || accepted.Status != "accepted" {
		t.Fatalf("accept stop: %+v, %v", accepted, err)
	}
	// Model a record accepted by the previous schema before upgrading.
	exec("UPDATE workspace_close_operation SET member_id = NULL WHERE operation_id = $1", accepted.ID)
	exec(Schema)
	want := environment.StopTarget{
		Allocation:  environment.Allocation{WorkspaceID: "work", MemberID: "alice", Key: "alloc", Template: "v1"},
		OperationID: accepted.ID, Instance: "pod", BindingVersion: "version", Volume: "volume",
	}
	run := func(name, status string, stop stopFunc) {
		t.Helper()
		exec("UPDATE workspace_close_operation SET next_attempt_at = now() WHERE operation_id = $1", accepted.ID)
		if err := s.advanceClose(ctx, stop, 200*time.Millisecond); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		op, err := s.lifecycleOperation(ctx, "alice", accepted.ID)
		if err != nil || op.ID != accepted.ID || op.Status != status {
			t.Fatalf("%s: operation %+v, %v", name, op, err)
		}
		r, err := s.load(ctx, "alice")
		complete := status == "succeeded"
		if err != nil || r.closing == complete || r.released != complete || r.volume.String != "volume" {
			t.Fatalf("%s: unexpected Workspace state %+v, %v", name, r, err)
		}
		if _, ok := s.Ready(ctx, "alice", "work"); ok {
			t.Fatalf("%s reopened access", name)
		}
	}
	checkTarget := func(got environment.StopTarget) {
		t.Helper()
		if got != want {
			t.Fatalf("unexpected stop target %+v", got)
		}
	}
	run("uncertain outcome", "pending_confirmation", func(_ context.Context, got environment.StopTarget) (environment.StopState, error) {
		checkTarget(got)
		return environment.StopPending, errors.New("result unknown")
	})
	run("result after provider timeout", "pending_confirmation", func(ctx context.Context, got environment.StopTarget) (environment.StopState, error) {
		checkTarget(got)
		<-ctx.Done()
		return environment.StopReleased, nil
	})
	retry, err := s.close(ctx, "alice", "work", "stop-key", "stop")
	if err != nil || retry.ID != accepted.ID || retry.Status != "pending_confirmation" {
		t.Fatalf("retry did not reuse operation: %+v, %v", retry, err)
	}
	noCall := func(context.Context, environment.StopTarget) (environment.StopState, error) {
		t.Fatal("must not call Provider for a mismatched binding or completed operation")
		return "", nil
	}
	exec("UPDATE default_workspace SET instance = 'wrong' WHERE workspace_id = 'work'")
	run("wrong binding", "pending_confirmation", noCall)
	exec("UPDATE default_workspace SET instance = 'pod' WHERE workspace_id = 'work'")
	exec("UPDATE default_workspace SET binding_mismatch_at = clock_timestamp() WHERE workspace_id = 'work'")
	inspector := &exitInitialProvider{}
	s.Provider = inspector
	run("binding still pending", "pending_confirmation", noCall)
	inspector.observation = environment.Observation{
		Allocation: want.Allocation, Volume: want.Volume, MountedVolume: want.Volume, DSHReady: true,
		Binding: environment.Binding{Instance: want.Instance, Version: want.BindingVersion, Target: "target", AppURL: "https://fixture"},
	}
	run("commit binding recovery before stopping", "pending_confirmation", noCall)
	run("suspension response lost", "pending_confirmation", func(_ context.Context, got environment.StopTarget) (environment.StopState, error) {
		checkTarget(got)
		// A suspended writer is no longer observable via InspectStopBinding.
		inspector.observation = environment.Observation{}
		return environment.StopPending, errors.New("suspension response lost")
	})
	run("late result for prior binding", "pending_confirmation", func(_ context.Context, got environment.StopTarget) (environment.StopState, error) {
		checkTarget(got)
		exec("UPDATE default_workspace SET version = 'new-version' WHERE workspace_id = 'work'")
		return environment.StopReleased, nil
	})
	exec("UPDATE default_workspace SET version = 'version' WHERE workspace_id = 'work'")
	run("confirmed original", "succeeded", func(_ context.Context, got environment.StopTarget) (environment.StopState, error) {
		checkTarget(got)
		if err := s.advanceClose(ctx, stopFunc(noCall), time.Second); err != nil {
			t.Fatalf("concurrent worker: %v", err)
		}
		return environment.StopReleased, nil
	})
	run("terminal replay", "succeeded", noCall)

	mux := http.NewServeMux()
	s.Register(mux, func(*http.Request) (auth.Session, error) { return auth.Session{MemberID: "alice"}, nil })
	for path, field := range map[string]string{
		"/api/v1/operations/" + accepted.ID: `"status":"succeeded"`,
		"/api/v1/workspaces/default":        `"environmentState":"released"`,
	} {
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, httptest.NewRequest("GET", "https://portal.example"+path, nil))
		if out.Code != 200 || !strings.Contains(out.Body.String(), field) {
			t.Fatalf("GET %s returned %d %s", path, out.Code, out.Body)
		}
	}
}
