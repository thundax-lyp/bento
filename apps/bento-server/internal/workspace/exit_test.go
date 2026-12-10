package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func TestExitRevokesImmediatelyAndRetainsAfterRelease(t *testing.T) {
	db := workspaceTestDB(t)
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(Schema)
	exec(`INSERT INTO bento_login_sessions VALUES
 ('operator-session','operator',now() + interval '1 hour'),
 ('member-session','member',now() + interval '1 hour'),
 ('second-session','member',now() + interval '1 hour')`)
	exec(`INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target)
 VALUES ('member','workspace','open','alloc','dsh','pvc/pv','pod','sandbox','http://pod')`)
	ctx := context.Background()
	notified := 0
	known := true
	service := Service{
		DB: db, Retention: 30 * time.Minute, Operators: map[string]bool{"operator": true},
		KnownMember: func(_ context.Context, _ *sql.Tx, member string) (bool, error) {
			return (known && member == "member") || member == "operator", nil
		},
		ExitSession: func(r *http.Request) (auth.Session, bool) {
			id := r.Header.Get("X-Test-Session")
			s := auth.Session{SessionID: id}
			err := db.QueryRow("SELECT member_id FROM bento_login_sessions WHERE session_id = $1", id).Scan(&s.MemberID)
			return s, err == nil
		},
		CloseMember: func(member string) {
			var revoked bool
			err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM bento_member_revocations WHERE member_id = $1)
 AND NOT EXISTS (SELECT 1 FROM bento_login_sessions WHERE member_id = $1)`, member).Scan(&revoked)
			if member != "member" || err != nil || !revoked {
				t.Errorf("disconnect fired before revocation committed: %q %t %v", member, revoked, err)
			}
			notified++
		},
	}
	mux := http.NewServeMux()
	service.Register(mux, func(r *http.Request) (string, bool) {
		session, ok := service.ExitSession(r)
		return session.MemberID, ok
	})
	send := func(method, path, session, origin, key, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://portal.example"+path, strings.NewReader(body))
		r.Header.Set("X-Test-Session", session)
		r.Header.Set("Origin", origin)
		r.Header.Set("Idempotency-Key", key)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, r)
		return out
	}
	const target = "/api/v1/ops/members/member/exit"
	const portal = "https://portal.example"
	const reason = `{"reason":"membership ended"}`
	for _, tc := range []struct {
		session, origin, key string
		want                 int
	}{
		{"", portal, "key", 401},
		{"member-session", portal, "key", 403},
		{"operator-session", "https://foreign.example", "key", 403},
		{"operator-session", portal, "", 400},
	} {
		if got := send("POST", target, tc.session, tc.origin, tc.key, reason).Code; got != tc.want {
			t.Fatalf("unauthorized or invalid exit returned %d, want %d", got, tc.want)
		}
	}
	var sessions int
	if err := db.QueryRow("SELECT count(*) FROM bento_login_sessions").Scan(&sessions); err != nil || sessions != 3 || notified != 0 {
		t.Fatalf("denied exit changed state: sessions=%d notifications=%d err=%v", sessions, notified, err)
	}
	accepted := send("POST", target, "operator-session", portal, "key", reason)
	var first exitResult
	location := accepted.Header().Get("Location")
	if accepted.Code != 202 || location == "" || json.Unmarshal(accepted.Body.Bytes(), &first) != nil ||
		first.Status != "pending_confirmation" || first.WriteReleased || first.RetrievalChannel != "" ||
		first.DisconnectRequestedAt == nil || first.RetainUntil == nil || first.RetainUntil.Sub(first.EffectiveAt) != service.Retention {
		t.Fatalf("invalid pending exit: %d %s", accepted.Code, accepted.Body)
	}
	known = false
	if retry := send("POST", target, "operator-session", portal, "key", reason); retry.Code != 202 || retry.Header().Get("Location") != location {
		t.Fatal("retry changed the exit identity after the member was removed from configuration")
	}
	if send("POST", target, "operator-session", portal, "key", `{"reason":"different"}`).Code != 409 ||
		send("GET", location, "member-session", "", "", "").Code != 401 ||
		send("GET", "/api/v1/workspaces/default", "second-session", "", "", "").Code != 401 {
		t.Fatal("conflicting retries or revoked sessions were accepted")
	}
	if _, err := service.acceptOpen(ctx, "member", "new-open"); !errors.Is(err, auth.ErrMemberRevoked) {
		t.Fatalf("exit did not block new allocation: %v", err)
	}
	attempt := func(state environment.StopState) {
		t.Helper()
		exec("UPDATE workspace_close_operation SET next_attempt_at = now()")
		if err := service.advanceClose(ctx, stopFunc(func(_ context.Context, target environment.StopTarget) (environment.StopState, error) {
			if target.MemberID != "member" || target.Instance != "pod" || target.Volume != "pvc/pv" {
				t.Fatalf("incorrect original binding %+v", target)
			}
			return state, nil
		}), time.Second); err != nil {
			t.Fatal(err)
		}
	}
	attempt(environment.StopPending)
	unconfirmed, err := service.getExit(ctx, first.ID)
	if err != nil || unconfirmed.Status != "pending_confirmation" || unconfirmed.RetrievalChannel != "" {
		t.Fatalf("unconfirmed stop exposed retrieval: %+v %v", unconfirmed, err)
	}
	attempt(environment.StopReleased)
	retained, err := service.getExit(ctx, first.ID)
	if err != nil || retained.Status != "succeeded" || retained.WorkspaceState != "retained" ||
		!retained.WriteReleased || retained.RetrievalChannel != "organization_ticket" || !retained.RetainUntil.Equal(*first.RetainUntil) {
		t.Fatalf("exit did not retain the original Workspace: %+v %v", retained, err)
	}
	exec("UPDATE workspace_member_exit SET retain_until = now() - interval '1 second'")
	expired, err := service.getExit(ctx, first.ID)
	if err != nil || expired.WorkspaceState != "retention_expired" || expired.RetrievalChannel != "" || notified != 2 {
		t.Fatalf("expiry or disconnect mismatch: %+v %d %v", expired, notified, err)
	}
	var volume string
	if err := db.QueryRow("SELECT volume FROM default_workspace WHERE member_id = 'member'").Scan(&volume); err != nil || volume != "pvc/pv" {
		t.Fatalf("retention changed the volume: %q %v", volume, err)
	}
	if _, err := service.acceptOpen(ctx, "member", "after-expiry"); !errors.Is(err, auth.ErrMemberRevoked) {
		t.Fatal("Workspace retention expiry restored member access")
	}
}

func TestExitDoesNotTreatPendingReopenAsRetained(t *testing.T) {
	db := workspaceTestDB(t)
	if _, err := db.Exec(Schema + `
 INSERT INTO bento_login_sessions VALUES ('operator-session','operator',now() + interval '1 hour');
 INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target)
 VALUES ('member','workspace','open','alloc','dsh','pvc/pv','pod','sandbox','http://pod');`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := Service{DB: db, Retention: time.Hour, KnownMember: func(_ context.Context, _ *sql.Tx, id string) (bool, error) { return id == "member", nil }}
	if _, err := s.close(ctx, "member", "workspace", "stop", "stop"); err != nil {
		t.Fatal(err)
	}
	if err := s.advanceClose(ctx, stopFunc(func(context.Context, environment.StopTarget) (environment.StopState, error) {
		return environment.StopReleased, nil
	}), time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := s.acceptOpen(ctx, "member", "reopen"); err != nil {
		t.Fatal(err)
	}
	id, err := s.exit(ctx, auth.Session{MemberID: "operator", SessionID: "operator-session"}, "member", "exit", "departed")
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.getExit(ctx, id)
	if err != nil || result.Status != "pending_confirmation" || result.WriteReleased || result.RetrievalChannel != "" {
		t.Fatalf("exit treated the old release as current: %+v, %v", result, err)
	}
	if err := s.advanceReopen(ctx, reopenFunc(func(context.Context, environment.ReopenTarget) (environment.Observation, error) {
		t.Fatal("exit allowed the previous reservation to start a writer")
		return environment.Observation{}, nil
	}), time.Second); err != nil {
		t.Fatal(err)
	}
	if _, ready := s.Ready(ctx, "member", "workspace"); ready {
		t.Fatal("exit reopened access")
	}
}

func TestExitReconcilesLateInitialBindingBeforeStop(t *testing.T) {
	db := workspaceTestDB(t)
	if _, err := db.Exec(Schema + `
 INSERT INTO bento_login_sessions VALUES ('operator-session','operator',now() + interval '1 hour');
 INSERT INTO default_workspace (member_id, workspace_id, operation_id, allocation_key, template)
 VALUES ('member','workspace','open','alloc','dsh');`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a := environment.Allocation{MemberID: "member", WorkspaceID: "workspace", Key: "alloc", Template: "dsh"}
	p := &exitInitialProvider{}
	s := Service{DB: db, Provider: p, Retention: time.Hour, KnownMember: func(_ context.Context, _ *sql.Tx, id string) (bool, error) { return id == "member", nil }}
	id, err := s.exit(ctx, auth.Session{MemberID: "operator", SessionID: "operator-session"}, "member", "exit", "departed")
	if err != nil {
		t.Fatal(err)
	}
	s.ensureInitial(ctx, a)
	if p.ensures != 0 {
		t.Fatal("stale initial-open request provisioned after revocation")
	}
	// Simulate an exit persisted before the fix, then restart with the current schema.
	if _, err := db.Exec(`UPDATE workspace_member_exit SET close_operation_id = NULL;
 DELETE FROM workspace_close_operation;` + Schema); err != nil {
		t.Fatal(err)
	}
	stops := 0
	advance := func() {
		t.Helper()
		if _, err := db.Exec("UPDATE workspace_close_operation SET next_attempt_at = now()"); err != nil {
			t.Fatal(err)
		}
		if err := s.advanceClose(ctx, stopFunc(func(_ context.Context, target environment.StopTarget) (environment.StopState, error) {
			stops++
			var stored string
			if err := db.QueryRow("SELECT instance FROM workspace_close_operation WHERE operation_id = $1", target.OperationID).Scan(&stored); err != nil ||
				stored != "pod" || target.Allocation != a || target.Volume != "pvc/pv" || target.Instance != stored {
				t.Fatalf("stop used an uncommitted or incorrect binding: %+v %v", target, err)
			}
			return environment.StopReleased, nil
		}), time.Second); err != nil {
			t.Fatal(err)
		}
	}
	advance()
	p.observation = environment.Observation{Allocation: a, Volume: "wrong", MountedVolume: "pvc/pv", DSHReady: true,
		Binding: environment.Binding{Instance: "pod", Version: "sandbox", Target: "http://pod", AppURL: "https://dsh.example"}}
	advance()
	p.observation.Volume = "pvc/pv"
	advance()
	pending, err := s.getExit(ctx, id)
	if err != nil || stops != 0 || pending.Status != "pending_confirmation" || pending.RetrievalChannel != "" {
		t.Fatalf("exit completed before release proof: %+v %d %v", pending, stops, err)
	}
	if _, ready := s.Ready(ctx, a.MemberID, a.WorkspaceID); ready {
		t.Fatal("late binding became accessible")
	}
	advance()
	retained, err := s.getExit(ctx, id)
	if err != nil || stops != 1 || retained.WorkspaceState != "retained" || !retained.WriteReleased {
		t.Fatalf("late original binding was not retained: %+v %d %v", retained, stops, err)
	}
}

type exitInitialProvider struct {
	ensures     int
	observation environment.Observation
}

func (p *exitInitialProvider) Ensure(context.Context, environment.Allocation) error {
	p.ensures++
	return nil
}

func (p *exitInitialProvider) Inspect(context.Context, environment.Allocation) (environment.Observation, error) {
	return p.observation, nil
}
