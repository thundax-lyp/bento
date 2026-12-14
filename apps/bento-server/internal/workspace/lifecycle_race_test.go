package workspace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

// The test Provider owns an OS lock for each live writer and writes through its
// own file descriptor. Contenders open a distinct descriptor on the same inode.
type exclusiveVolume struct {
	mu      sync.Mutex
	path    string
	writer  *os.File
	current environment.Observation
}

func (v *exclusiveVolume) bind(o environment.Observation) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	file, err := os.OpenFile(v.path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return err
	}
	v.writer, v.current = file, o
	return nil
}

func (v *exclusiveVolume) release(instance, version string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.current.Instance != instance || v.current.Version != version {
		return errors.New("writer binding changed")
	}
	if v.writer == nil {
		return nil
	}
	err := v.writer.Close()
	v.writer = nil
	return err
}

func (v *exclusiveVolume) Ensure(context.Context, environment.Allocation) error {
	return errors.New("initial provisioning is outside this test")
}

func (v *exclusiveVolume) Inspect(context.Context, environment.Allocation) (environment.Observation, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.writer == nil {
		return environment.Observation{}, nil
	}
	return v.current, nil
}

func TestLifecycleCompetitionAndLateCloseHTTP(t *testing.T) {
	for _, kind := range []string{"stop", "release"} {
		t.Run(kind, func(t *testing.T) {
			db := workspaceTestDB(t)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := db.ExecContext(ctx, query, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec(Schema)
			exec(`INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target)
 VALUES ('member','work','initial','alloc','v1','original','old','v1','http://old')`)

			volume := &exclusiveVolume{path: filepath.Join(t.TempDir(), "proof")}
			allocation := environment.Allocation{MemberID: "member", WorkspaceID: "work", Key: "alloc", Template: "v1"}
			observation := func(instance, version string) environment.Observation {
				return environment.Observation{
					Allocation: allocation, Volume: "original", MountedVolume: "original", DSHReady: true,
					Binding: environment.Binding{Instance: instance, Version: version, Target: "http://" + instance,
						AppURL: "https://" + instance + ".example", LaunchToken: instance},
				}
			}
			old, replacement := observation("old", "v1"), observation("new", "v2")
			if err := volume.bind(old); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				volume.mu.Lock()
				defer volume.mu.Unlock()
				if volume.writer != nil {
					volume.writer.Close()
				}
			})
			const proof = "original Workspace bytes\n"
			if _, err := volume.writer.WriteString(proof); err != nil {
				t.Fatal(err)
			}
			inode, err := volume.writer.Stat()
			if err != nil {
				t.Fatal(err)
			}
			assertWriter := func(expected environment.Observation) {
				t.Helper()
				got, err := volume.Inspect(ctx, allocation)
				if err != nil || got != expected {
					t.Fatalf("writer = %+v, expected %+v (%v)", got, expected, err)
				}
				probe, err := os.OpenFile(volume.path, os.O_RDWR, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer probe.Close()
				err = syscall.Flock(int(probe.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
				if expected.Instance == "" && err != nil || expected.Instance != "" && !errors.Is(err, syscall.EWOULDBLOCK) {
					t.Fatalf("second descriptor lock with writer %q: %v", expected.Instance, err)
				}
			}

			otherProvider := &openTestProvider{bindings: make(map[environment.Allocation]environment.Observation), visible: true}
			s := Service{DB: db, Provider: volume, Template: "v1"}
			other := Service{DB: db, Provider: otherProvider, Template: "v1"}
			accepted, allowReceipt := make(chan struct{}), make(chan struct{})
			var blockReceipt sync.Once
			s.CloseWorkspace = func(string) {
				blockReceipt.Do(func() {
					close(accepted)
					select {
					case <-allowReceipt:
					case <-ctx.Done():
					}
				})
			}
			mux := http.NewServeMux()
			s.Register(mux, func(*http.Request) (auth.Session, error) {
				return auth.Session{MemberID: "member"}, nil
			})
			otherMux := http.NewServeMux()
			other.Register(otherMux, func(*http.Request) (auth.Session, error) {
				return auth.Session{MemberID: "other"}, nil
			})
			mux.Handle("/other/", http.StripPrefix("/other", otherMux))
			server := httptest.NewServer(mux)
			defer server.Close()
			defer cancel()
			const base = "/api/v1/workspaces/default"
			closePath := "/api/v1/workspaces/work/" + kind
			type response struct {
				code     int
				location string
				body     []byte
				err      error
			}
			send := func(method, path, key string) response {
				req, err := http.NewRequestWithContext(ctx, method, server.URL+path, nil)
				if err != nil {
					return response{err: err}
				}
				req.Header.Set("Idempotency-Key", key)
				res, err := server.Client().Do(req)
				if err != nil {
					return response{err: err}
				}
				defer res.Body.Close()
				raw, err := io.ReadAll(res.Body)
				return response{code: res.StatusCode, location: res.Header.Get("Location"), body: raw, err: err}
			}
			check := func(res response, status int) response {
				t.Helper()
				if res.err != nil || res.code != status {
					t.Fatalf("HTTP status=%d wanted=%d body=%s err=%v", res.code, status, res.body, res.err)
				}
				return res
			}
			readOperation := func(res response, wantKind, wantStatus string) operation {
				t.Helper()
				var op operation
				if err := json.Unmarshal(res.body, &op); err != nil || op.ID == "" || op.Kind != wantKind || op.Status != wantStatus {
					t.Fatalf("operation=%+v wanted=%s/%s err=%v", op, wantKind, wantStatus, err)
				}
				return op
			}
			assertSummary := func(state, url string) summary {
				t.Helper()
				res := check(send("GET", base, ""), http.StatusOK)
				var got summary
				if err := json.Unmarshal(res.body, &got); err != nil || got.WorkspaceID != "work" ||
					got.EnvironmentState != state || got.AppURL != url {
					t.Fatalf("summary=%+v wanted=%s %s err=%v", got, state, url, err)
				}
				return got
			}
			await := func(ch <-chan struct{}, description string) {
				t.Helper()
				select {
				case <-ch:
				case <-ctx.Done():
					t.Fatalf("waiting for %s: %v", description, ctx.Err())
				}
			}

			// The close request remains in flight when a different client submits open.
			closeReceipt := make(chan response, 1)
			go func() { closeReceipt <- send("POST", closePath, "close-key") }()
			await(accepted, "close acceptance")
			check(send("POST", base+"/open", "reopen-key"), http.StatusConflict)
			closing := assertSummary("closing", "")
			assertWriter(old)
			close(allowReceipt)
			res := check(<-closeReceipt, http.StatusAccepted)
			closeOp := readOperation(res, kind, "accepted")
			if closing.CloseOperationID != closeOp.ID || closing.CloseKind != kind ||
				check(send("POST", closePath, "close-key"), http.StatusAccepted).location != res.location {
				t.Fatal("the close summary and replay must identify the original operation")
			}
			closeLocation := res.location

			// The actual old writer is gone, but the owner of this worker
			// transaction loses its context before the Provider returns.
			oldAttempt, cancelOld := context.WithCancel(ctx)
			defer cancelOld()
			oldStopped := make(chan struct{})
			returnOldResult := make(chan struct{})
			late := make(chan error, 1)
			stopWriter := func(target environment.StopTarget) (environment.StopState, error) {
				if target.OperationID != closeOp.ID || target.Allocation != allocation || target.Volume != old.Volume ||
					target.Instance != old.Instance || target.BindingVersion != old.Version {
					return environment.StopPending, fmt.Errorf("wrong close target: %+v", target)
				}
				if err := volume.release(target.Instance, target.BindingVersion); err != nil {
					return environment.StopPending, err
				}
				return environment.StopReleased, nil
			}
			go func() {
				late <- s.advanceClose(oldAttempt, stopFunc(func(_ context.Context, target environment.StopTarget) (environment.StopState, error) {
					result, err := stopWriter(target)
					close(oldStopped)
					select {
					case <-returnOldResult:
					case <-ctx.Done():
					}
					return result, err
				}), 10*time.Second)
			}()
			await(oldStopped, "old writer termination")
			assertWriter(environment.Observation{})
			assertSummary("closing", "")
			check(send("POST", base+"/open", "reopen-key"), http.StatusConflict)
			otherReceipt := check(send("POST", "/other"+base+"/open", "other-open"), http.StatusAccepted)
			otherOpen := readOperation(otherReceipt, "open", "pending_confirmation")
			check(send("GET", otherReceipt.location, ""), http.StatusNotFound)
			otherState := check(send("GET", "/other"+otherReceipt.location, ""), http.StatusOK)
			var otherResult operation
			if err := json.Unmarshal(otherState.body, &otherResult); err != nil ||
				otherResult.ID != otherOpen.ID || otherResult.Status != "succeeded" {
				t.Fatalf("another member could not open while release was unconfirmed: %s (%v)", otherState.body, err)
			}
			assertWriter(environment.Observation{})
			cancelOld()

			// A replacement worker confirms the same original target via
			// an independent transaction before the delayed result arrives.
			retry := stopFunc(func(_ context.Context, target environment.StopTarget) (environment.StopState, error) {
				return stopWriter(target)
			})
			for {
				if err := s.advanceClose(ctx, retry, time.Second); err != nil {
					t.Fatal(err)
				}
				var current operation
				res := check(send("GET", closeLocation, ""), http.StatusOK)
				if err := json.Unmarshal(res.body, &current); err != nil {
					t.Fatal(err)
				}
				if current.Status == "succeeded" {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("replacement close worker could not recover the original operation")
				case <-time.After(10 * time.Millisecond):
				}
			}
			assertSummary("released", "")

			// While reopen owns the reservation but has not published the new
			// binding, a new close gets 409 and the old key reads its old result.
			res = check(send("POST", base+"/open", "reopen-key"), http.StatusAccepted)
			openLocation := res.location
			reopenOp := readOperation(res, "open", "pending_confirmation")
			if pending := assertSummary("provisioning", ""); pending.OpenOperationID != reopenOp.ID || pending.PreparationPhase != "checking_reopen" {
				t.Fatalf("pending reopen summary: %+v", pending)
			}
			reopenStarted, allowReopen := make(chan struct{}), make(chan struct{})
			reopenDone := make(chan error, 1)
			go func() {
				reopenDone <- s.advanceReopen(ctx, reopenFunc(func(attempt context.Context, target environment.ReopenTarget) (environment.Observation, error) {
					close(reopenStarted)
					select {
					case <-allowReopen:
					case <-attempt.Done():
						return environment.Observation{}, attempt.Err()
					}
					if target.OperationID != reopenOp.ID || target.Released.OperationID != closeOp.ID ||
						target.Released.Allocation != allocation || target.Released.Instance != old.Instance ||
						target.Released.BindingVersion != old.Version || target.Released.Volume != old.Volume {
						return environment.Observation{}, fmt.Errorf("wrong reopen target: %+v", target)
					}
					return replacement, volume.bind(replacement)
				}), 10*time.Second)
			}()
			await(reopenStarted, "reopen reservation")
			check(send("POST", closePath, "another-close"), http.StatusConflict)
			replay := check(send("POST", closePath, "close-key"), http.StatusAccepted)
			if replay.location != closeLocation || readOperation(replay, kind, "succeeded").ID != closeOp.ID {
				t.Fatal("late close replay changed the completed operation")
			}
			if check(send("POST", base+"/open", "reopen-key"), http.StatusAccepted).location != openLocation {
				t.Fatal("reopen replay lost the reservation")
			}
			check(send("POST", base+"/open", "another-reopen"), http.StatusConflict)
			assertWriter(environment.Observation{})
			close(allowReopen)
			if err := <-reopenDone; err != nil {
				t.Fatal(err)
			}
			assertSummary("ready", replacement.AppURL)
			assertWriter(replacement)

			// Deliver the successful old result only after publishing the new
			// binding. It cannot write with the canceled worker transaction.
			close(returnOldResult)
			if err := <-late; !errors.Is(err, context.Canceled) && !errors.Is(err, sql.ErrTxDone) {
				t.Fatalf("late result did not encounter a canceled transaction: %v", err)
			}
			assertSummary("ready", replacement.AppURL)
			assertWriter(replacement)
			if b, ready := s.Ready(ctx, "member", "work"); !ready || b != replacement.Binding {
				t.Fatalf("active binding = %+v ready=%t", b, ready)
			}
			readOperation(check(send("GET", closeLocation, ""), http.StatusOK), kind, "succeeded")
			readOperation(check(send("GET", openLocation, ""), http.StatusOK), "open", "succeeded")
			info, err := os.Stat(volume.path)
			if err != nil || !os.SameFile(inode, info) {
				t.Fatalf("original path changed inode: %v", err)
			}
			data, err := os.ReadFile(volume.path)
			if err != nil || sha256.Sum256(data) != sha256.Sum256([]byte(proof)) {
				t.Fatalf("original path changed content: %v", err)
			}
			t.Logf("close=%s reopen=%s writer=%s/%s original path sha256=%x", closeOp.ID, reopenOp.ID,
				replacement.Instance, replacement.Version, sha256.Sum256(data))
		})
	}
}
