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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

type testRetrievalRunner struct {
	read  func(environment.RetrievalTarget, io.Writer) (environment.RetrievalResult, error)
	clean func(environment.RetrievalTarget) (string, error)
}

func (r testRetrievalRunner) Retrieve(_ context.Context, target environment.RetrievalTarget, out io.Writer) (environment.RetrievalResult, error) {
	return r.read(target, out)
}

func (r testRetrievalRunner) CleanRetrieval(_ context.Context, target environment.RetrievalTarget) (string, error) {
	return r.clean(target)
}

func TestRetrievalAcceptanceHTTP(t *testing.T) {
	db := workspaceTestDB(t)
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(Schema + `
 INSERT INTO bento_member_admissions (issuer, subject, member_id, reason, actor_id)
 VALUES ('issuer','operator','operator','test fixture','');
 SELECT bento_set_member_role('operator','operator','test grant');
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
 VALUES ('workspace-destruction-request','workspace','exited','previous application','destroy');
 UPDATE workspace_allocation_admission SET enabled = false WHERE backend = 'kubernetes';`)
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
		DB: db, ExitSession: identity.FromRequest, SharedRoles: true,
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
	service.Register(mux, identity.ReadSession)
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
	var openFailure map[string]string
	const newOpen = "/api/v1/workspaces/default/open"
	locationBeforeRetrieval, rejected := send("POST", newOpen, "member", portal.URL, "new-open", "", 503)
	if err := json.Unmarshal([]byte(rejected), &openFailure); err != nil ||
		locationBeforeRetrieval != "" || openFailure["code"] != allocationPausedCode {
		t.Fatalf("new allocation should be blocked during retrieval: location=%q body=%s err=%v",
			locationBeforeRetrieval, rejected, err)
	}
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
	beforeInvalid := checks.Load()

	post("key", strings.Replace(payload, "approved handover", "", 1), 400)
	post("key", strings.Replace(payload, "ORG-42", "", 1), 400)
	var accepted bool
	if err := db.QueryRow("SELECT EXISTS (SELECT FROM workspace_retrieval_operation)").Scan(&accepted); err != nil || accepted {
		t.Fatalf("rejected retrieval persisted: %v (%v)", accepted, err)
	}
	idle := service
	idle.Retrier = testRetrievalRunner{
		clean: func(environment.RetrievalTarget) (string, error) {
			t.Fatal("rejected retrieval reached cleanup")
			return "", nil
		},
		read: func(environment.RetrievalTarget, io.Writer) (environment.RetrievalResult, error) {
			t.Fatal("rejected retrieval reached reader")
			return environment.RetrievalResult{}, nil
		},
	}
	if err := idle.advanceRetrieval(t.Context()); err != nil || checks.Load() != beforeInvalid {
		t.Fatalf("invalid retrieval triggered provider verification: %d -> %d (%v)", beforeInvalid, checks.Load(), err)
	}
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

	const content = "BEN-A03 isolated synthetic report\x00\xff"
	var cleanupAttempts, reads int
	var interrupted, loseVolume, revokeActor, cannotStart bool
	service.Retrier = testRetrievalRunner{
		clean: func(target environment.RetrievalTarget) (string, error) {
			cleanupAttempts++
			var cleanup string
			if err := db.QueryRow("SELECT cleanup_status FROM workspace_retrieval_operation WHERE operation_id = $1",
				target.OperationID).Scan(&cleanup); err != nil || cleanup != "pending_confirmation" {
				t.Fatalf("Kubernetes accessed before committing cleanup marker: %q %v", cleanup, err)
			}
			if cannotStart {
				return "recovered-reader", nil
			}
			return "", nil
		},
		read: func(target environment.RetrievalTarget, out io.Writer) (environment.RetrievalResult, error) {
			reads++
			if target.RelativePath != "docs/report.pdf" || target.Released.Volume != "pvc/pv" ||
				target.Released.OperationID != "close" || target.Released.MemberID != "exited" {
				t.Fatalf("worker changed authorized scope: %+v", target)
			}
			if cannotStart {
				return environment.RetrievalResult{Cleanup: "not_started"}, environment.ErrRetainedVolumeUnverified
			}
			if _, err := io.WriteString(out, content); err != nil {
				t.Fatal(err)
			}
			if revokeActor {
				lockCtx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				tx, err := db.BeginTx(lockCtx, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback()
				if err := auth.LockMember(lockCtx, tx, "operator"); err != nil {
					t.Fatalf("operator lock held during Kubernetes I/O: %v", err)
				}
				if _, err := tx.ExecContext(lockCtx, "INSERT INTO bento_member_revocations VALUES ('operator', now())"); err != nil {
					t.Fatal(err)
				}
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
			}
			if loseVolume {
				blocked.Store(true)
			}
			if interrupted {
				return environment.RetrievalResult{JobUID: "reader-interrupted", Cleanup: "pending_confirmation"}, errors.New("cleanup interrupted")
			}
			return environment.RetrievalResult{JobUID: "reader-1", Cleanup: "confirmed"}, nil
		},
	}
	assertDrained := func(want bool) {
		t.Helper()
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var workspace string
		if err := tx.QueryRowContext(t.Context(), "SELECT workspace_id FROM default_workspace WHERE workspace_id = 'workspace' FOR UPDATE").Scan(&workspace); err != nil {
			t.Fatal(err)
		}
		got, err := retrievalsDrained(t.Context(), tx, workspace)
		if err != nil || got != want {
			t.Fatalf("destruction sees retrievals drained = %t, want %t (%v)", got, want, err)
		}
	}
	advance := func() {
		t.Helper()
		if err := service.advanceRetrieval(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	readResult := func(path, status, cleanup string, staged bool) {
		t.Helper()
		_, read := send("GET", path, "operator", "", "", "", 200)
		var state retrievalResult
		if err := json.Unmarshal([]byte(read), &state); err != nil || state.Status != status ||
			state.Cleanup != cleanup || (state.Staged != nil && *state.Staged != staged) ||
			(staged && state.Staged == nil) || strings.Contains(read, content) || strings.Contains(read, "docs/report.pdf") {
			t.Fatalf("unexpected execution state: %s (%v)", read, err)
		}
	}
	advance()
	readResult(location, "extracted", "confirmed", true)
	assertDrained(false)
	claimPath := "/api/v1/ops/retrievals/" + receipt.ID + "/claims"
	_, operation := send("GET", location, "operator", "", "", "", 200)
	if !strings.Contains(operation, claimPath) {
		t.Fatal("missing claim entry on extracted operation")
	}
	const claimPayload = `{"ticketId":"ORG-42","claimantVerificationRef":"verification-7"}`
	claim := func(key, payload string, want int) (string, string) {
		t.Helper()
		return send("POST", claimPath, "operator", portal.URL, key, payload, want)
	}
	checkAudit := func(auditPath, outcome string, authorized bool) {
		t.Helper()
		var audit struct {
			ActorID, OperationID, Outcome, ExternalHandoff string
			AuthorizedAt                                   *time.Time
		}
		_, data := send("GET", auditPath, "operator", "", "", "", 200)
		if err := json.Unmarshal([]byte(data), &audit); err != nil || audit.OperationID != receipt.ID ||
			audit.ActorID != "operator" || audit.Outcome != outcome || audit.ExternalHandoff != "unconfirmed" ||
			(audit.AuthorizedAt != nil) != authorized || strings.Contains(data, "ORG-42") ||
			strings.Contains(data, "verification-7") || strings.Contains(data, "docs/report.pdf") ||
			strings.Contains(data, "synthetic report") {
			t.Fatalf("unexpected claim audit: %+v (%v)", audit, err)
		}
	}
	send("POST", claimPath, "member", portal.URL, "claim", claimPayload, 403)
	send("POST", claimPath, "exited", portal.URL, "claim", claimPayload, 401)
	send("POST", claimPath, "operator", "https://foreign.example", "claim", claimPayload, 403)
	const delivered = `{"ticketId":"ORG-42","evidenceRef":"synthetic-delivery-receipt","outcome":"delivered"}`
	handoff := func(auditPath, payload string, want int) {
		t.Helper()
		_, response := send("PUT", auditPath+"/handoff", "operator", portal.URL, "", payload, want)
		if response != "" && want != 404 {
			t.Fatalf("handoff write disclosed data: %s", response)
		}
	}
	checkHandoff := func(auditPath, outcome, reason string) string {
		t.Helper()
		_, data := send("GET", auditPath, "operator", "", "", "", 200)
		var audit struct {
			OperationID, ExternalHandoff, HandoffActorID, HandoffReason string
			HandoffRecordedAt                                           *time.Time
		}
		if err := json.Unmarshal([]byte(data), &audit); err != nil || audit.OperationID != receipt.ID ||
			audit.ExternalHandoff != outcome || audit.HandoffActorID != "operator" || audit.HandoffReason != reason ||
			audit.HandoffRecordedAt == nil {
			t.Fatalf("unexpected handoff audit: %s (%v)", data, err)
		}
		for _, private := range []string{"ORG-42", "verification-7", "docs/report.pdf", "synthetic report",
			"synthetic-delivery-receipt", "synthetic-rejection-evidence"} {
			if strings.Contains(data, private) {
				t.Fatalf("handoff audit disclosed private data: %s", data)
			}
		}
		return data
	}
	recordRejection := func(auditPath, reason string) {
		t.Helper()
		payload := fmt.Sprintf(`{"ticketId":"ORG-42","evidenceRef":"synthetic-rejection-evidence","outcome":"rejected","reason":%q}`, reason)
		handoff(auditPath, payload, 204)
		first := checkHandoff(auditPath, "rejected", reason)
		handoff(auditPath, payload, 204)
		if checkHandoff(auditPath, "rejected", reason) != first {
			t.Fatal("rejection replay changed the audit")
		}
	}
	for _, wrong := range []string{"ORG-42", "verification-7"} {
		auditPath, _ := claim(wrong, strings.Replace(claimPayload, wrong, "other", 1), 409)
		checkAudit(auditPath, "eligibility_denied", false)
		handoff(auditPath, delivered, 409)
		if wrong == "verification-7" {
			recordRejection(auditPath, "identity_mismatch")
		} else {
			recordRejection(auditPath, "other")
		}
	}
	auditPath, claimed := claim("claim", claimPayload, 200)
	if claimed != content {
		t.Fatal("claimed bytes differ from isolated fixture")
	}
	checkAudit(auditPath, "server_write_completed", true)
	send("GET", auditPath, "member", "", "", "", 403)
	send("PUT", auditPath+"/handoff", "member", portal.URL, "", delivered, 403)
	send("PUT", auditPath+"/handoff", "exited", portal.URL, "", delivered, 401)
	send("PUT", auditPath+"/handoff", "operator", "https://foreign.example", "", delivered, 403)
	handoff(strings.Replace(auditPath, receipt.ID, "unknown-op", 1), delivered, 404)
	handoff(auditPath, strings.Replace(delivered, "ORG-42", "unrelated", 1), 409)
	blocked.Store(true)
	handoff(auditPath, delivered, 409)
	blocked.Store(false)
	handoff(auditPath, delivered, 204)
	deliveryAudit := checkHandoff(auditPath, "delivered", "")
	handoff(auditPath, delivered, 204)
	handoff(auditPath, strings.Replace(delivered, "synthetic-delivery-receipt", "different", 1), 409)
	if checkHandoff(auditPath, "delivered", "") != deliveryAudit {
		t.Fatal("delivery replay changed the audit")
	}
	var evidenceScope, evidenceDigest string
	if err := db.QueryRow(`SELECT r.relative_path, r.staging_sha256
 FROM workspace_retrieval_handoff h JOIN workspace_retrieval_claim c USING (claim_id)
 JOIN workspace_retrieval_operation r USING (operation_id)
 WHERE h.evidence_ref = 'synthetic-delivery-receipt' AND r.ticket_id = 'ORG-42' AND r.operation_id = $1`,
		receipt.ID).Scan(&evidenceScope, &evidenceDigest); err != nil || evidenceScope != "docs/report.pdf" ||
		evidenceDigest != fmt.Sprintf("%x", sha256.Sum256([]byte(claimed))) {
		t.Fatalf("receipt did not resolve to the exact original authorization: %v", err)
	}
	if replayPath, replay := claim("claim", claimPayload, 409); replayPath != auditPath || replay != "" {
		t.Fatal("replay changed the audit location or resent file bytes")
	}
	// Hold a simulated interrupted write open while retrying over HTTPS.
	var interruptedID, operatorSession string
	if err := db.QueryRow(`INSERT INTO workspace_retrieval_claim (operation_id, actor_id, idempotency_key)
 VALUES ($1, 'operator', 'interrupted-claim') RETURNING claim_id`, receipt.ID).Scan(&interruptedID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT session_id FROM bento_login_sessions WHERE member_id = 'operator'").Scan(&operatorSession); err != nil {
		t.Fatal(err)
	}
	requestCtx, cancelRequest := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancelRequest()
	writer := interruptedClaimWriter{
		ResponseRecorder: httptest.NewRecorder(),
		started:          make(chan struct{}),
		release:          make(chan struct{}),
	}
	done := make(chan error, 1)
	go func() {
		done <- service.sendRetrievalClaim(requestCtx, writer, auth.Session{MemberID: "operator", SessionID: operatorSession},
			receipt.ID, interruptedID, retrievalClaimInput{"ORG-42", "verification-7"})
	}()
	select {
	case <-writer.started:
	case err := <-done:
		t.Fatalf("send stopped before writing: %v", err)
	case <-requestCtx.Done():
		t.Fatal(requestCtx.Err())
	}
	interruptedAudit := claimPath + "/" + interruptedID
	func() {
		defer close(writer.release)
		checkAudit(interruptedAudit, "unconfirmed", false)
		if replayPath, replay := claim("interrupted-claim", claimPayload, 409); replayPath != interruptedAudit || replay != "" {
			t.Fatal("in-flight replay changed the audit location or attempted a new send")
		}
		var unused string
		err := db.QueryRow(`SELECT workspace_id FROM default_workspace WHERE workspace_id = 'workspace'
 FOR UPDATE SKIP LOCKED`).Scan(&unused)
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("workspace was available for destruction while the write was in flight: %v", err)
		}
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	checkAudit(interruptedAudit, "write_interrupted", true)
	if _, retried := claim("retry-after-interruption", claimPayload, 200); retried != content {
		t.Fatal("explicit retry did not return the original file")
	}
	var contents []byte
	var digest, job string
	var size int
	if err := db.QueryRow(`SELECT staging_bytes, staging_sha256, staging_size, job_uid
 FROM workspace_retrieval_operation WHERE operation_id = $1`, receipt.ID).Scan(&contents, &digest, &size, &job); err != nil || string(contents) != content || digest != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) ||
		size != len(content) || job != "reader-1" {
		t.Fatalf("wrong staging or audit evidence: size=%d job=%q err=%v", size, job, err)
	}
	if replayLocation, replay := post("key", payload, 202); replayLocation != location || replay != body {
		t.Fatalf("execution changed the receipt: %s %s", replayLocation, replay)
	}
	interrupted = true
	interruptedLocation, _ := post("interrupted", payload, 202)
	advance()
	readResult(interruptedLocation, "cleanup_pending", "pending_confirmation", false)
	assertDrained(false)
	exec("UPDATE workspace_retrieval_operation SET retry_after = clock_timestamp() WHERE execution_status = 'cleanup_pending'")
	advance()
	readResult(interruptedLocation, "failed", "confirmed", false)
	if cleanupAttempts != 3 || reads != 2 {
		t.Fatalf("unexpected read and cleanup counts: %d %d", reads, cleanupAttempts)
	}
	interrupted = false
	cannotStart = true
	recoveredLocation, _ := post("recovered", payload, 202)
	exec(`UPDATE workspace_retrieval_operation SET execution_status = 'running', cleanup_status = 'pending_confirmation'
 WHERE idempotency_key = 'recovered'`)
	advance()
	readResult(recoveredLocation, "failed", "confirmed", false)
	if err := db.QueryRow("SELECT job_uid FROM workspace_retrieval_operation WHERE idempotency_key = 'recovered'").Scan(&job); err != nil || job != "recovered-reader" {
		t.Fatalf("lost original cleanup evidence after a retry that did not start: %q (%v)", job, err)
	}
	cannotStart = false
	loseVolume = true
	lostLocation, _ := post("volume-changed", payload, 202)
	advance()
	readResult(lostLocation, "ineligible", "confirmed", false)
	blocked.Store(false)
	loseVolume = false
	revokeActor = true
	revokedLocation, _ := post("operator-revoked", payload, 202)
	advance()
	exec("DELETE FROM bento_member_revocations WHERE member_id = 'operator'")
	readResult(revokedLocation, "ineligible", "confirmed", false)
	revokeActor = false
	lockedLocation, _ := post("before-destruction", payload, 202)
	pendingHandoff, _ := claim("pending-handoff", claimPayload, 200)
	exec("UPDATE workspace_member_exit SET retain_until = clock_timestamp() - interval '1 second'")
	handoff(pendingHandoff, delivered, 409)
	expiredAudit, _ := claim("expired", claimPayload, 409)
	checkAudit(expiredAudit, "eligibility_denied", false)
	recordRejection(expiredAudit, "retention_expired")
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
	lockedAudit, _ := claim("destroying", claimPayload, 409)
	checkAudit(lockedAudit, "eligibility_denied", false)
	handoff(pendingHandoff, delivered, 409)
	recordRejection(lockedAudit, "destruction_accepted")
	handoff(auditPath, delivered, 204)
	if checkHandoff(auditPath, "delivered", "") != deliveryAudit {
		t.Fatal("destruction changed historical delivery evidence")
	}
	post("destroying", payload, 409)
	post("key", payload, 409)
	if checks.Load() != before {
		t.Fatal("destruction-locked requests reached the provider")
	}
	readResult(location, "extracted", "confirmed", false)
	disabled := service
	disabled.Retrier = nil
	if err := disabled.advanceRetrieval(t.Context()); err != nil {
		t.Fatal(err)
	}
	var liveCopies int
	if err := db.QueryRow("SELECT count(*) FROM workspace_retrieval_operation WHERE staging_bytes IS NOT NULL").Scan(&liveCopies); err != nil || liveCopies != 0 {
		t.Fatalf("private copy survived destruction lock with the runner disabled: %d (%v)", liveCopies, err)
	}
	advance()
	readResult(lockedLocation, "ineligible", "confirmed", false)
	assertDrained(true)
	if reads != 5 {
		t.Fatal("destruction-locked request started extraction")
	}

	rows, err := db.Query(`SELECT operation_id, workspace_id, exit_operation_id, close_operation_id, volume,
 actor_id, idempotency_key, ticket_id, claimant_verification_ref, relative_path, reason, accepted_at
 FROM workspace_retrieval_operation WHERE idempotency_key = 'key'`)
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

// interruptedClaimWriter simulates a response stream failing after a partial write.
type interruptedClaimWriter struct {
	*httptest.ResponseRecorder
	started, release chan struct{}
}

func (w interruptedClaimWriter) SetWriteDeadline(time.Time) error { return nil }

func (w interruptedClaimWriter) Write(data []byte) (int, error) {
	close(w.started)
	<-w.release
	n, _ := w.ResponseRecorder.Write(data[:1])
	return n, io.ErrClosedPipe
}
