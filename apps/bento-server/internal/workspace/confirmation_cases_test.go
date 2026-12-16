package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func TestPendingConfirmationCases(t *testing.T) {
	db, dsn := workspaceTestConnection(t)
	other, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	timing, err := config.LoadTiming(func(name string) string {
		if name == "BENTO_WORKSPACE_CONFIRMATION_REMINDER_AFTER" {
			return "60s"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now().UTC().Truncate(time.Millisecond)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(Schema)
	provider := &openTestProvider{bindings: make(map[environment.Allocation]environment.Observation)}
	destroyer := &destructionTestProvider{}
	first := Service{Destroyer: destroyer, DB: db, Timeouts: timing, Provider: provider, Template: "v1", Operators: map[string]bool{"operator": true}}
	second := first
	second.DB = other

	initial, err := first.acceptOpen(ctx, "alice", "original-open")
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE default_workspace SET open_accepted_at = $1 WHERE member_id = 'alice'`, start)
	alice, err := first.load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target, closing, released)
 VALUES ('bob','stop-work','stop-open','bob-key','v1','vol','pod','version','target',true,false),
 ('carol','release-work','release-open','carol-key','v1','vol','pod','version','target',true,false),
 ('dana','reopen-work','first-reopen','dana-key','v1','vol','pod','version','target',false,true),
 ('eve','exit-work','exit-open','eve-key','v1','vol','pod','version','target',true,false),
 ('frank','destroy-work','destroy-open','frank-key','v1','original','pod','version','target',true,false),
 ('gina','bound-work','bound-open','gina-key','v1','vol','pod','version','target',false,false)`)
	exec(`UPDATE default_workspace SET open_accepted_at = $1, binding_mismatch_at = $1::timestamptz + interval '30 seconds' WHERE member_id = 'gina'`, start)
	exec(`INSERT INTO workspace_close_operation
 (operation_id, workspace_id, idempotency_key, kind, status, created_at, member_id, allocation_key, template, instance, binding_version, volume)
 SELECT CASE workspace_id WHEN 'exit-work' THEN 'exit-stop' ELSE workspace_id || '-close' END, workspace_id,
 CASE workspace_id WHEN 'exit-work' THEN 'exit:eve-exit' WHEN 'destroy-work' THEN 'exit:frank-exit' ELSE 'close' END,
 CASE workspace_id WHEN 'release-work' THEN 'release' ELSE 'stop' END,
 CASE WHEN released THEN 'succeeded' ELSE 'pending_confirmation' END,
 $1, member_id, allocation_key, template, instance, version, volume
 FROM default_workspace WHERE member_id NOT IN ('alice', 'gina')`, start)
	exec(`INSERT INTO workspace_member_exit
 (operation_id, member_id, workspace_id, close_operation_id, actor_id, reason, idempotency_key, effective_at)
 VALUES ('eve-exit','eve','exit-work','exit-stop','operator','private','exit',$1)`, start)
	exec(`INSERT INTO workspace_member_exit
 (operation_id, member_id, workspace_id, close_operation_id, actor_id, reason, idempotency_key, effective_at)
 VALUES ('frank-exit','frank','destroy-work','destroy-work-close','operator','private','exit',$1)`, start)
	exec(`INSERT INTO workspace_destruction_request (request_id, workspace_id, applicant_id, reason, idempotency_key)
 VALUES ('request','destroy-work','frank','private','request');
 INSERT INTO workspace_destruction_confirmation
 (confirmation_id, request_id, workspace_id, member_id, actor_id, allocation_key, template, instance, binding_version, volume,
 scope, backup_policy, created_at, expires_at)
 VALUES ('confirmation','request','destroy-work','frank','operator','frank-key','v1','pod','version','original',
 'workspace_and_dsh','retain_separately',now(),now() + interval '1 hour');
 INSERT INTO bento_login_sessions VALUES ('ops-session', 'operator', now() + interval '1 hour')`)
	actor := auth.Session{SessionID: "ops-session", MemberID: "operator"}
	destroyInput := destructionInput{ConfirmationID: "confirmation", Reason: "private"}
	destroy, err := first.acceptDestruction(ctx, actor, "destroy-work", "destroy", destroyInput)
	if err != nil || destroy.WorkspaceState != "destruction_locked" || len(destroy.PendingChecks) != 1 ||
		destroy.PendingChecks[0] != "write_release" {
		t.Fatalf("destruction was not locked while fencing: %+v %v", destroy, err)
	}
	exec(`UPDATE workspace_destruction_operation SET accepted_at = $1 WHERE operation_id = $2`, start, destroy.ID)
	runDestruction := func() {
		t.Helper()
		exec(`UPDATE workspace_destruction_operation SET next_attempt_at = now() WHERE operation_id = $1`, destroy.ID)
		if err := second.advanceDestruction(ctx); err != nil {
			t.Fatal(err)
		}
	}
	runDestruction()
	if destroyer.prepares != 1 || destroyer.attempts != 0 {
		t.Fatalf("destruction worker advanced before fencing: %+v", destroyer)
	}

	reopen, err := first.acceptOpen(ctx, "dana", "reopen")
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE workspace_reopen_operation SET accepted_at = $1 WHERE operation_id = $2`, start, reopen.ID)

	mux := http.NewServeMux()
	second.Register(mux, func(r *http.Request) (auth.Session, error) {
		return auth.Session{MemberID: r.Header.Get("X-Test-Identity")}, nil
	})
	read := func(path, member string, status int) []confirmationCase {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Test-Identity", member)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		if out.Code != status || out.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s for %q: %d %s", path, member, out.Code, out.Body)
		}
		var cases []confirmationCase
		if status == http.StatusOK {
			if err := json.Unmarshal(out.Body.Bytes(), &cases); err != nil {
				t.Fatal(err)
			}
		}
		return cases
	}
	reconcile := func(s Service, age time.Duration) {
		t.Helper()
		if err := s.reconcileConfirmationCases(ctx, start.Add(age)); err != nil {
			t.Fatal(err)
		}
	}
	const opsPath = "/api/v1/ops/confirmation-cases"
	const memberPath = "/api/v1/workspaces/confirmation-cases"
	reconcile(first, 60*time.Second-time.Millisecond)
	if cases := read(opsPath, "operator", 200); len(cases) != 0 {
		t.Fatalf("reminded early: %+v", cases)
	}
	for _, replay := range []struct {
		member, key, id string
	}{{"alice", "original-open", initial.ID}, {"dana", "reopen", reopen.ID}} {
		if op, err := second.acceptOpen(ctx, replay.member, replay.key); err != nil || op.ID != replay.id {
			t.Fatalf("replay lost original operation: %+v %v", op, err)
		}
	}
	replayedDestroy, err := second.acceptDestruction(ctx, actor, "destroy-work", "destroy", destroyInput)
	if err != nil || replayedDestroy.ID != destroy.ID {
		t.Fatalf("destruction replay lost the original operation: %+v %v", replayedDestroy, err)
	}
	exec(`UPDATE workspace_close_operation SET next_attempt_at = now() + interval '1 hour';
 UPDATE workspace_reopen_operation SET next_attempt_at = now() + interval '1 hour';
 UPDATE workspace_destruction_operation SET next_attempt_at = now() + interval '1 hour'`)
	results := make(chan error, 2)
	for _, replica := range []Service{first, second} {
		go func() { results <- replica.reconcileConfirmationCases(ctx, start.Add(time.Minute)) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	reconcile(second, 61*time.Second)

	expected := map[string]string{
		initial.ID: "initial_open", reopen.ID: "reopen", "stop-work-close": "stop",
		"release-work-close": "release", "eve-exit": "exit", "frank-exit": "exit", destroy.ID: "destroy",
	}
	assertCases := func(closed bool) {
		t.Helper()
		cases := read(opsPath, "operator", 200)
		if len(cases) != len(expected) {
			t.Fatalf("want %d cases, got %+v", len(expected), cases)
		}
		for _, c := range cases {
			if c.Kind != expected[c.OperationID] || !c.StartedAt.Equal(start) || !c.RemindedAt.Equal(start.Add(time.Minute)) {
				t.Fatalf("wrong original operation or time: %+v", c)
			}
			if closed {
				closedAt := start.Add(63 * time.Second)
				if c.Kind == "destroy" {
					closedAt = start.Add(64 * time.Second)
				}
				if c.Status != "closed" || c.ClosedAt == nil || !c.ClosedAt.Equal(closedAt) ||
					c.ClosedBy == nil || *c.ClosedBy != "system:confirmation-reconciler" ||
					c.Evidence == nil || c.Residual == nil || c.NextAction == nil {
					t.Fatalf("missing conclusion or audit: %+v", c)
				}
				if c.Kind == "destroy" && (*c.Evidence != "online_deletion_and_storage_confirmed" || *c.Residual != "capacity_backups") {
					t.Fatalf("wrong destruction evidence: %+v", c)
				}
			} else if c.Status != "protected" || c.ClosedAt != nil || c.ClosedBy != nil || c.Evidence != nil {
				t.Fatalf("unknown outcome closed: %+v", c)
			}
		}
	}
	assertCases(false)
	read(opsPath, "", 401)
	read(opsPath, "alice", 403)
	if cases := read(memberPath, "alice", 200); len(cases) != 1 || cases[0].OperationID != initial.ID {
		t.Fatalf("wrong member projection: %+v", cases)
	}
	if cases := read(memberPath+"?workspaceId=destroy-work", "alice", 200); len(cases) != 0 {
		t.Fatal("leaked another member's case")
	}

	for member, workspace := range map[string]string{
		"alice": alice.WorkspaceID, "bob": "stop-work", "carol": "release-work",
		"dana": "reopen-work", "eve": "exit-work", "frank": "destroy-work",
	} {
		if _, ready := second.Ready(ctx, member, workspace); ready {
			t.Fatalf("unconfirmed workspace became writable: %s", workspace)
		}
	}
	if _, err := second.acceptOpen(ctx, "frank", "competing-open"); !errors.Is(err, errReopenConflict) {
		t.Fatalf("destruction lock did not reject reopen: %v", err)
	}

	provider.visible = true
	if _, ready := second.Ready(ctx, "alice", alice.WorkspaceID); !ready {
		t.Fatal("original allocation was not recovered")
	}
	// A recorded instance cannot close the initial case while a later binding
	// observation has invalidated access to that same allocation.
	exec(`UPDATE default_workspace SET binding_mismatch_at = now() WHERE member_id = 'alice'`)
	reconcile(first, 62*time.Second)
	if cases := read(memberPath, "alice", 200); len(cases) != 1 || cases[0].Status != "protected" {
		t.Fatalf("binding pending confirmation was prematurely closed: %+v", cases)
	}
	if _, ready := second.Ready(ctx, "alice", alice.WorkspaceID); !ready {
		t.Fatal("matching evidence did not clear the pending binding")
	}
	exec(`UPDATE workspace_close_operation SET next_attempt_at = now() WHERE status = 'pending_confirmation'`)
	stop := stopFunc(func(context.Context, environment.StopTarget) (environment.StopState, error) {
		return environment.StopReleased, nil
	})
	for range 4 {
		if err := second.advanceClose(ctx, stop, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE workspace_reopen_operation SET next_attempt_at = now() WHERE operation_id = $1`, reopen.ID)
	err = second.advanceReopen(ctx, reopenFunc(func(_ context.Context, target environment.ReopenTarget) (environment.Observation, error) {
		return environment.Observation{
			Allocation: target.Released.Allocation, Volume: "vol", MountedVolume: "vol", DSHReady: true,
			Binding: environment.Binding{Instance: "next-pod", Version: "next-version", Target: "http://new", AppURL: "https://work.example", LaunchToken: "test-token"},
		}, nil
	}), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	runDestruction() // Persist the original target after write-release confirmation.
	runDestruction() // The first delete attempt has an unknown outcome.
	reconcile(second, 63*time.Second)
	for _, c := range read(opsPath+"?workspaceId=destroy-work", "operator", 200) {
		if c.OperationID == destroy.ID && c.Status != "protected" {
			t.Fatalf("unknown deletion was closed: %+v", c)
		}
	}
	runDestruction() // Online deletion is confirmed, storage receipt is still missing.
	reconcile(second, 64*time.Second)
	cases := read(opsPath+"?workspaceId=destroy-work", "operator", 200)
	if len(cases) != 2 || cases[0].OperationID != destroy.ID || cases[0].Status != "protected" {
		t.Fatalf("missing storage receipt did not keep the case open: %+v", cases)
	}
	runDestruction() // Storage receipt arrives on retry.

	reconcile(first, 64*time.Second)
	reconcile(second, 65*time.Second)
	assertCases(true)
	if cases := read(memberPath, "alice", 200); len(cases) != 1 || cases[0].Status != "closed" || cases[0].ClosedBy != nil || cases[0].Evidence != nil || cases[0].NextAction != nil {
		t.Fatalf("wrong member conclusion: %+v", cases)
	}
	// A replay must not attribute a legacy closure to the current worker.
	exec("UPDATE workspace_confirmation_case SET closed_by = NULL WHERE operation_id = $1", initial.ID)
	reconcile(second, 66*time.Second)
	if cases := read(opsPath+"?workspaceId="+alice.WorkspaceID, "operator", 200); len(cases) != 1 || cases[0].Status != "closed" || cases[0].ClosedBy != nil {
		t.Fatalf("legacy closure gained an executor: %+v", cases)
	}
	exec("UPDATE default_workspace SET " + markMismatch + " WHERE member_id='gina'")
	reconcile(first, 89*time.Second)
	if list := read(memberPath, "gina", 200); len(list) != 0 {
		t.Fatal("old allocation caused premature reminder")
	}
	reconcile(second, 90*time.Second)
	reconcile(first, 91*time.Second)
	list := read(memberPath, "gina", 200)
	if len(list) != 1 || list[0].Kind != "binding_check" || list[0].Status != "protected" {
		t.Fatalf("missing binding reminder: %+v", list)
	}
	exec("UPDATE default_workspace SET binding_mismatch_at=NULL, mismatch_since=NULL WHERE member_id='gina'")
	reconcile(second, 92*time.Second)
	list = read(memberPath, "gina", 200)
	if len(list) != 1 || list[0].Status != "closed" {
		t.Fatalf("binding case did not close: %+v", list)
	}
	exec("UPDATE default_workspace SET binding_mismatch_at=$1 WHERE member_id='gina'", start.Add(93*time.Second))
	reconcile(first, 153*time.Second)
	if list = read(memberPath, "gina", 200); len(list) != 2 || list[0].Status != "protected" || list[0].OperationID == list[1].OperationID {
		t.Fatalf("binding recurrence lost: %+v", list)
	}
}
