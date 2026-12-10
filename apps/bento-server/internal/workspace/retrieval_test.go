package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func TestRetrievalAcceptanceHTTP(t *testing.T) {
	db := workspaceTestDB(t)
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(Schema + `
 INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, released)
 VALUES ('exited','workspace','open','alloc','dsh','pvc/pv','instance','version',true);
 INSERT INTO bento_member_revocations VALUES ('exited', now());
 INSERT INTO workspace_close_operation
 (operation_id, workspace_id, idempotency_key, kind, status, member_id, allocation_key, template, instance, binding_version, volume)
 VALUES ('close','workspace','stop','stop','succeeded','exited','alloc','dsh','instance','version','pvc/pv');
 INSERT INTO workspace_member_exit
 (operation_id, member_id, actor_id, reason, idempotency_key, workspace_id, close_operation_id, retain_until)
 VALUES ('exit','exited','operator','departed','exit','workspace','close',now() + interval '1 hour');
 INSERT INTO workspace_destruction_request (request_id, workspace_id, applicant_id, reason, idempotency_key)
 VALUES ('workspace-destruction-request','workspace','exited','previous application','destroy');`)
	for _, member := range []string{"operator", "member", "exited"} {
		if _, err := db.Exec(`INSERT INTO bento_login_sessions VALUES ($1,$2,now() + interval '1 hour')`,
			fmt.Sprintf("%x", sha256.Sum256([]byte(member+"-token"))), member); err != nil {
			t.Fatal(err)
		}
	}

	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": "http://" + r.Host})
	}))
	defer issuer.Close()
	mux := http.NewServeMux()
	portal := httptest.NewTLSServer(mux)
	defer portal.Close()
	identity, err := auth.New(t.Context(), issuer.URL, "test", "", portal.URL, nil, db, nil)
	if err != nil {
		t.Fatal(err)
	}

	var blocked atomic.Bool
	var checks atomic.Int32
	service := Service{
		DB: db, ExitSession: identity.FromRequest, Operators: map[string]bool{"operator": true},
		VerifyRetained: func(_ context.Context, got environment.StopTarget) error {
			checks.Add(1)
			want := environment.StopTarget{
				Allocation:  environment.Allocation{WorkspaceID: "workspace", MemberID: "exited", Key: "alloc", Template: "dsh"},
				OperationID: "close", Volume: "pvc/pv", Instance: "instance", BindingVersion: "version",
			}
			if got != want {
				t.Errorf("wrong retained binding: %+v", got)
			}
			if blocked.Load() {
				return environment.ErrRetainedVolumeUnverified
			}
			return nil
		},
	}
	service.Register(mux, func(r *http.Request) (string, bool) {
		session, ok := identity.FromRequest(r)
		return session.MemberID, ok
	})
	client := portal.Client()
	client.Timeout = 15 * time.Second
	send := func(method, path, member, origin, key, payload string, want int) (string, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, portal.URL+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		if member != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: member + "-token"})
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Idempotency-Key", key)
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != want {
			t.Fatalf("%s %s as %q: status %d, want %d, body %q, err %v", method, path, member, response.StatusCode, want, body, err)
		}
		return response.Header.Get("Location"), string(body)
	}

	const route = "/api/v1/ops/workspaces/workspace/retrievals"
	const payload = `{"ticketId":"ORG-42","claimantVerificationRef":"verification-7","relativePath":"docs/report.pdf","reason":"approved handover"}`
	post := func(key, body string, want int) (string, string) {
		t.Helper()
		return send("POST", route, "operator", portal.URL, key, body, want)
	}
	send("POST", route, "", portal.URL, "key", payload, 401)
	send("POST", route, "exited", portal.URL, "key", payload, 401)
	send("POST", route, "member", portal.URL, "key", payload, 403)
	send("POST", route, "operator", "https://foreign.example", "key", payload, 403)
	send("POST", strings.Replace(route, "/workspace/", "/missing/", 1), "operator", portal.URL, "key", payload, 404)
	post("", payload, 400)
	for _, path := range []string{".", "../report.pdf", "/docs/report.pdf", "docs//report.pdf", ""} {
		post("key", strings.Replace(payload, "docs/report.pdf", path, 1), 400)
	}
	post("key", strings.Replace(payload, "verification-7", "", 1), 400)
	exec("UPDATE default_workspace SET released = false")
	post("key", payload, 409)
	exec("UPDATE default_workspace SET released = true, version = 'other'")
	post("key", payload, 409)
	if checks.Load() != 0 {
		t.Fatal("ineligible requests reached the provider")
	}
	exec("UPDATE default_workspace SET version = 'version'")
	blocked.Store(true)
	post("key", payload, 409)
	blocked.Store(false)

	location, body := post("key", payload, 202)
	var receipt retrievalResult
	if err := json.Unmarshal([]byte(body), &receipt); err != nil || receipt.ID == "" ||
		receipt.Kind != "retrieval" || receipt.Status != "accepted" || receipt.WorkspaceID != "workspace" ||
		receipt.AcceptedAt.IsZero() || location != "/api/v1/operations/"+receipt.ID {
		t.Fatalf("unexpected receipt: %q %s (%v)", location, body, err)
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(body), &fields); err != nil || len(fields) != 5 {
		t.Fatalf("unexpected response fields: %s (%v)", body, err)
	}
	if replayLocation, replay := post("key", payload, 202); replayLocation != location || replay != body {
		t.Fatalf("replay changed the receipt: %s %s", replayLocation, replay)
	}
	post("key", strings.Replace(payload, "report.pdf", "other.pdf", 1), 409)
	send("GET", location, "member", "", "", "", 404)

	exec("UPDATE workspace_member_exit SET retain_until = clock_timestamp() - interval '1 second'")
	post("expired", payload, 409)
	post("key", payload, 409)
	exec("UPDATE workspace_member_exit SET retain_until = clock_timestamp() + interval '1 hour'")

	const opsWorkspace = "/api/v1/ops/workspaces/workspace"
	_, confirmed := send("POST", opsWorkspace+"/destruction-confirmations", "operator", portal.URL, "",
		`{"requestId":"workspace-destruction-request","memberId":"exited","scope":"workspace_and_dsh","backupPolicy":"retain_separately"}`, 201)
	var confirmation destructionConfirmation
	if err := json.Unmarshal([]byte(confirmed), &confirmation); err != nil || confirmation.ID == "" {
		t.Fatalf("invalid destruction confirmation: %s (%v)", confirmed, err)
	}
	send("POST", opsWorkspace+"/destroy", "operator", portal.URL, "destroy",
		fmt.Sprintf(`{"confirmationId":%q,"reason":"retire retained workspace"}`, confirmation.ID), 202)
	before := checks.Load()
	post("destroying", payload, 409)
	post("key", payload, 409)
	if checks.Load() != before {
		t.Fatal("destruction-locked requests reached the provider")
	}
	if _, read := send("GET", location, "operator", "", "", "", 200); read != body {
		t.Fatalf("GET changed the persisted receipt: %s", read)
	}

	rows, err := db.Query(`SELECT operation_id, workspace_id, exit_operation_id, close_operation_id, volume,
 actor_id, idempotency_key, ticket_id, claimant_verification_ref, relative_path, reason, accepted_at
 FROM workspace_retrieval_operation`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var id, workspace, exit, closeID, volume, actor, key string
	var input retrievalInput
	var acceptedAt time.Time
	if !rows.Next() {
		t.Fatalf("receipt missing from database: %v", rows.Err())
	}
	err = rows.Scan(&id, &workspace, &exit, &closeID, &volume, &actor, &key,
		&input.TicketID, &input.ClaimantVerificationRef, &input.RelativePath, &input.Reason, &acceptedAt)
	if err != nil || id != receipt.ID || workspace != "workspace" || exit != "exit" || closeID != "close" ||
		volume != "pvc/pv" || actor != "operator" || key != "key" ||
		input != (retrievalInput{"ORG-42", "verification-7", "docs/report.pdf", "approved handover"}) ||
		!acceptedAt.Equal(receipt.AcceptedAt) || rows.Next() || rows.Err() != nil {
		t.Fatalf("unexpected audit record: %q %q %q %q %q %q %q %+v %s (%v)",
			id, workspace, exit, closeID, volume, actor, key, input, acceptedAt, err)
	}
}
