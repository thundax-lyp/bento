package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

func TestDispositionAudit(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db := isolationDatabase(t, dsn)
	issuer := admissionIssuer(t)
	defer issuer.Close()
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	host := portal.Listener.Addr().String()
	members := map[auth.Identity]string{}
	for _, subject := range []string{"owner", "member", "operator", "exited"} {
		members[auth.Identity{Issuer: issuer.URL, Subject: subject}] = subject
	}
	handler, err := serverHandler(t.Context(), config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: issuer.URL,
		ClientID: "bento", ClientSecret: "test", Members: members,
		Operators:  map[string]bool{"operator": true},
		Kubernetes: config.Kubernetes{AppDomain: "env.test"},
	}, &workspace.Service{DB: db, Provider: &dispositionProvider{}, Template: "audit-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()

	// Model persisted records from each independent executor. Existing worker
	// tests exercise the underlying transitions; this verifies their joins.
	_, err = db.Exec(`
 INSERT INTO default_workspace (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, released)
 VALUES ('owner','audit-work','audit-open','audit-key','dsh','private-volume','private-instance','v1',true),
 ('member','other-work','other-open','other-key','dsh',NULL,NULL,NULL,false);
 INSERT INTO workspace_close_operation
 (operation_id, workspace_id, idempotency_key, kind, status, member_id, allocation_key, template, instance, binding_version, volume)
 VALUES ('audit-close','audit-work','exit:audit-exit','stop','succeeded','owner','audit-key','dsh','private-instance','v1','private-volume');
 INSERT INTO workspace_member_exit
 (operation_id, member_id, actor_id, reason, idempotency_key, workspace_id, close_operation_id, retain_until, restored_at)
 VALUES ('audit-exit','owner','exit-operator','approved departure','private-exit-key','audit-work','audit-close',now() + interval '1 hour',now());
 INSERT INTO workspace_retrieval_operation
 (operation_id, workspace_id, exit_operation_id, close_operation_id, volume, actor_id, idempotency_key,
 ticket_id, claimant_verification_ref, relative_path, reason, accepted_at, execution_status, cleanup_status, finished_at)
 VALUES ('audit-retrieval','audit-work','audit-exit','audit-close','private-volume','retrieval-operator','private-retrieval-key',
 'AUDIT-TICKET','private-verification','private/file.pdf','approved handover',now(),'extracted','confirmed',now());
 INSERT INTO workspace_retrieval_claim (claim_id, operation_id, actor_id, idempotency_key, authorized_at, outcome, finished_at)
 VALUES ('audit-claim','audit-retrieval','claim-operator','private-claim-key',now(),'server_write_completed',now());
 INSERT INTO workspace_destruction_request (request_id, workspace_id, applicant_id, reason, idempotency_key)
 VALUES ('audit-request','audit-work','owner','retire original workspace','request-key'),
 ('unrelated-request','audit-work','owner','unrelated request','another-key');
 INSERT INTO workspace_destruction_confirmation
 (confirmation_id, request_id, workspace_id, member_id, actor_id, allocation_key, template, instance, binding_version,
 volume, scope, backup_policy, created_at, expires_at)
 VALUES ('private-confirmation','audit-request','audit-work','owner','confirm-operator','audit-key','dsh','private-instance',
 'v1','private-volume','workspace_and_dsh','retain_separately',now(),now() + interval '5 minutes');
 INSERT INTO workspace_destruction_operation
 (operation_id, workspace_id, confirmation_id, actor_id, idempotency_key, reason, online_deleted_at, storage_receipt)
 VALUES ('audit-destroy','audit-work','private-confirmation','destroy-operator','private-destroy-key','approved destruction',
 now(),jsonb_build_object('CompletedAt', now(), 'private', 'private-receipt'));
 INSERT INTO workspace_confirmation_case
 (operation_id, workspace_id, kind, started_at, reminded_at, closed_at, evidence, residual, next_action)
 VALUES ('audit-destroy','audit-work','destroy',now(),now(),now(),
 'online_deletion_and_storage_confirmed','capacity_backups','check_destruction_receipts'),
 ('other-open','other-work','initial_open',now(),now(),NULL,NULL,NULL,NULL);
 INSERT INTO bento_member_revocations VALUES ('exited', now());
 `)
	if err != nil {
		t.Fatal(err)
	}

	// Browser uses the real OIDC and portal. The same fixture is also exercised
	// over HTTP even when Chromium is unavailable.
	for _, member := range []string{"operator", "owner", "member", "exited"} {
		if _, err := db.Exec(`INSERT INTO bento_login_sessions (session_id, member_id, expires_at)
 VALUES (encode(sha256(convert_to($1 || '-audit-token', 'UTF8')), 'hex'), $1, now() + interval '1 hour')`, member); err != nil {
			t.Fatal(err)
		}
	}
	call := func(role, method, path, data string, status int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, portal.URL+path, strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: role + "-audit-token"})
		req.Header.Set("Origin", portal.URL)
		response, err := portal.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != status {
			t.Fatalf("%s %s as %s: got %d, want %d, body %s, err %v", method, path, role, response.StatusCode, status, body, err)
		}
		return string(body)
	}
	check := func(body string, present, absent []string) {
		t.Helper()
		for _, value := range present {
			if !strings.Contains(body, value) {
				t.Errorf("missing %q in %s", value, body)
			}
		}
		for _, value := range absent {
			if strings.Contains(body, value) {
				t.Errorf("unexpected %q in %s", value, body)
			}
		}
	}

	const disposition = "/api/v1/ops/workspaces/audit-work/disposition"
	const tickets = "/api/v1/ops/disposition-tickets"
	const claim = "/api/v1/ops/retrievals/audit-retrieval/claims/audit-claim"
	const request = "/api/v1/workspaces/audit-work/destruction-requests/audit-request"
	const cases = "/api/v1/workspaces/confirmation-cases"
	const opsCases = "/api/v1/ops/confirmation-cases"
	const ticket = `{"ticketId":"AUDIT-TICKET"}`
	secrets := []string{"private-verification", "private/file.pdf", "private-confirmation", "private-receipt", "AUDIT-TICKET", "private-claim-key"}
	check(call("operator", "GET", disposition, "", 200),
		[]string{"audit-exit", "approved departure", "exit-operator", "audit-retrieval", "approved handover", "retrieval-operator",
			"audit-claim", "server_write_completed", "audit-request", "audit-destroy", "destroy-operator", "approved destruction",
			"confirm-operator", "authorizedAt", "workspace_and_dsh", "retain_separately",
			`"onlineDeletion":"confirmed"`, `"storageReclamation":"confirmed"`,
			`"capacityRecovery":"pending_confirmation"`, `"backupState":"pending_confirmation"`}, secrets)
	check(call("operator", "POST", tickets, ticket, 200),
		[]string{`"workspaceId":"audit-work"`, `"operationId":"audit-retrieval"`}, append(secrets, "private-volume"))
	if got := strings.TrimSpace(call("operator", "POST", tickets, `{"ticketId":"AUDIT"}`, 200)); got != "[]" {
		t.Fatalf("prefix must not match a ticket: %s", got)
	}
	check(call("operator", "GET", claim, "", 200),
		[]string{"claim-operator", "audit-retrieval", "authorizedAt", "server_write_completed", `"externalHandoff":"unconfirmed"`},
		append(secrets, "private-volume"))
	call("operator", "GET", strings.ReplaceAll(claim, "audit-retrieval", "other-operation"), "", 404)
	check(call("operator", "GET", opsCases+"?workspaceId=audit-work", "", 200),
		[]string{"audit-destroy", "closed", "online_deletion_and_storage_confirmed", "capacity_backups"}, secrets)

	ownerResult := call("owner", "GET", request, "", 200)
	check(ownerResult,
		[]string{"audit-destroy", `"onlineDeletion":"confirmed"`, `"storageReclamation":"confirmed"`,
			`"capacityRecovery":"pending_confirmation"`, `"backupState":"pending_confirmation"`},
		append(secrets, "private-volume", "destroy-operator", "confirm-operator", "approved destruction", "pendingChecks"))
	check(call("owner", "GET", strings.ReplaceAll(request, "audit-request", "unrelated-request"), "", 200),
		[]string{"submitted"}, []string{"audit-destroy", "disposition"})
	check(call("owner", "GET", cases, "", 200), []string{"audit-destroy", "closed"},
		[]string{"other-work", "evidence", "residual", "nextAction", "confirm-operator"})
	call("member", "GET", request, "", 404)
	call("member", "GET", "/api/v1/operations/audit-destroy", "", 404)
	call("member", "GET", "/api/v1/operations/audit-exit", "", 404)
	call("member", "GET", "/api/v1/operations/audit-retrieval", "", 404)
	call("exited", "GET", request, "", 401)
	for _, path := range []string{disposition, claim, opsCases} {
		call("member", "GET", path, "", 403)
	}
	call("member", "POST", tickets, ticket, 403)
	var ownCases []json.RawMessage
	body := call("member", "GET", cases+"?workspaceId=audit-work", "", 200)
	if err := json.Unmarshal([]byte(body), &ownCases); err != nil || ownCases == nil || len(ownCases) != 0 {
		t.Fatalf("foreign workspace filter must return an empty list: %s (%v)", body, err)
	}

	t.Run("browser", func(t *testing.T) {
		module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
		if module == "" {
			t.Skip("set BENTO_TEST_PLAYWRIGHT_MODULE to run Chromium acceptance")
		}
		cmd := exec.CommandContext(t.Context(), "node", "../../../../scripts/acceptance/ben-13-04-browser.mjs",
			module, portal.URL, issuer.URL)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("browser: %v\n%s", err, output)
		}
	})
}
