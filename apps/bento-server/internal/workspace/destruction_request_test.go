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
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func TestDestructionRequestHTTP(t *testing.T) {
	db := workspaceTestDB(t)
	if _, err := db.Exec(Schema + `
 INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target)
 VALUES ('alice','alice-work','alice-open','alice-key','v1','original','pod','version','http://pod'),
        ('bob','bob-work','bob-open','bob-key','v1',NULL,NULL,NULL,NULL);`); err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"alice", "bob", "operator", "reviewer"} {
		if _, err := db.Exec(`INSERT INTO bento_login_sessions VALUES ($1,$2,now() + interval '1 hour')`,
			fmt.Sprintf("%x", sha256.Sum256([]byte(member+"-token"))), member); err != nil {
			t.Fatal(err)
		}
	}

	// Use the production cookie and session lookup with seeded test sessions.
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

	binding := environment.Binding{Instance: "pod", Version: "version", Target: "http://pod", AppURL: "https://alice.example"}
	service := Service{DB: db, ExitSession: identity.FromRequest, Operators: map[string]bool{"operator": true, "reviewer": true}, Provider: &exitInitialProvider{
		observation: environment.Observation{
			Allocation: environment.Allocation{WorkspaceID: "alice-work", MemberID: "alice", Key: "alice-key", Template: "v1"},
			Binding:    binding, Volume: "original", MountedVolume: "original", DSHReady: true,
		},
	}}
	service.TwoOperators = true
	service.Retention = time.Hour
	service.Timeouts, err = config.LoadTiming(func(key string) string {
		if key == "BENTO_DESTRUCTION_CONFIRMATION_TTL" {
			return "45s"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	service.KnownMember = func(_ context.Context, _ *sql.Tx, member string) (bool, error) {
		return member == "alice", nil
	}
	service.Register(mux, identity.ReadSession)

	send := func(method, path, member, origin, key, reason string, want int) (string, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, portal.URL+path, strings.NewReader(reason))
		if err != nil {
			t.Fatal(err)
		}
		if member != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: member + "-token"})
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Idempotency-Key", key)
		response, err := portal.Client().Do(req)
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

	const requests = "/api/v1/workspaces/alice-work/destruction-requests"
	const reason = `{"reason":"retire old data"}`
	_, before := send("GET", "/api/v1/workspaces/default", "alice", "", "", "", 200)
	if !strings.Contains(before, `"environmentState":"ready"`) {
		t.Fatalf("workspace must start ready: %s", before)
	}
	send("POST", requests, "", portal.URL, "key", reason, 401)
	send("POST", requests, "alice", "https://foreign.example", "key", reason, 403)
	send("POST", requests, "bob", portal.URL, "key", reason, 404)
	send("POST", requests, "operator", portal.URL, "key", reason, 404)
	send("POST", requests, "alice", portal.URL, "", reason, 400)
	send("POST", requests, "alice", portal.URL, "key", `{"reason":"valid","applicantId":"bob"}`, 400)

	location, created := send("POST", requests, "alice", portal.URL, "key", reason, 201)
	var stored destructionRequest
	if err := json.Unmarshal([]byte(created), &stored); err != nil ||
		stored.ID == "" || stored.WorkspaceID != "alice-work" || stored.Reason != "retire old data" ||
		stored.Status != "submitted" || stored.CreatedAt.IsZero() || location != requests+"/"+stored.ID {
		t.Fatalf("unexpected created request: %q %s (%v)", location, created, err)
	}
	for _, member := range []string{"alice", "operator"} {
		if _, body := send("GET", location, member, "", "", "", 200); body != created {
			t.Fatalf("read as %s changed the request: %s", member, body)
		}
	}
	if replayLocation, body := send("POST", requests, "alice", portal.URL, "key", reason, 201); replayLocation != location || body != created {
		t.Fatalf("retry changed the request: %s %s", replayLocation, body)
	}
	send("POST", requests, "alice", portal.URL, "key", `{"reason":"changed"}`, 409)
	send("GET", location, "bob", "", "", "", 404)
	send("GET", strings.Replace(location, "alice-work", "bob-work", 1), "alice", "", "", "", 404)
	send("GET", location, "", "", "", "", 401)
	send("POST", "/api/v1/ops/workspaces/alice-work/destroy", "alice", portal.URL, "key", reason, 403)

	const confirmations = "/api/v1/ops/workspaces/alice-work/destruction-confirmations"
	input := fmt.Sprintf(`{"requestId":%q,"memberId":"alice","scope":"workspace_and_dsh","backupPolicy":"retain_separately"}`, stored.ID)
	send("POST", confirmations, "", portal.URL, "", input, 401)
	send("POST", confirmations, "alice", portal.URL, "", input, 403)
	send("POST", confirmations, "operator", "https://foreign.example", "", input, 403)
	send("POST", confirmations, "operator", portal.URL, "", strings.Replace(input, "retain_separately", "delete", 1), 400)
	send("POST", confirmations, "operator", portal.URL, "", strings.Replace(input, "workspace_and_dsh", "workspace_only", 1), 400)
	send("POST", confirmations, "operator", portal.URL, "", strings.Replace(input, "alice", "bob", 1), 404)
	send("POST", strings.Replace(confirmations, "alice-work", "bob-work", 1), "operator", portal.URL, "", input, 404)
	bobLocation, _ := send("POST", "/api/v1/workspaces/bob-work/destruction-requests", "bob", portal.URL, "bob-key", reason, 201)
	bobRequest := bobLocation[strings.LastIndex(bobLocation, "/")+1:]
	send("POST", confirmations, "operator", portal.URL, "", strings.Replace(input, stored.ID, bobRequest, 1), 404)
	bobInput := strings.Replace(strings.Replace(input, stored.ID, bobRequest, 1), "alice", "bob", 1)
	send("POST", strings.Replace(confirmations, "alice-work", "bob-work", 1), "operator", portal.URL, "", bobInput, 409)
	_, confirmationBody := send("POST", confirmations, "operator", portal.URL, "", input, 201)
	var confirmation destructionConfirmation
	if err := json.Unmarshal([]byte(confirmationBody), &confirmation); err != nil || confirmation.ID == "" ||
		!confirmation.ExpiresAt.After(time.Now()) || strings.Contains(confirmationBody, "original") {
		t.Fatalf("unexpected confirmation: %s (%v)", confirmationBody, err)
	}
	var persisted bool
	if err := db.QueryRow(`SELECT count(*) = 1 AND bool_and(confirmation_id = $1 AND request_id = $2
 AND workspace_id = 'alice-work' AND member_id = 'alice' AND actor_id = 'operator'
 AND allocation_key = 'alice-key' AND template = 'v1' AND instance = 'pod'
 AND binding_version = 'version' AND volume = 'original'
 AND scope = 'workspace_and_dsh' AND backup_policy = 'retain_separately'
 AND expires_at = $3 AND expires_at = created_at + interval '45 seconds')
 FROM workspace_destruction_confirmation`, confirmation.ID, stored.ID, confirmation.ExpiresAt).Scan(&persisted); err != nil || !persisted {
		t.Fatalf("unexpected persisted confirmation: matches=%v err=%v", persisted, err)
	}

	var records int
	var applicant, storedReason string
	if err := db.QueryRow(`SELECT count(*), min(applicant_id), min(reason) FROM workspace_destruction_request WHERE workspace_id = 'alice-work'`).
		Scan(&records, &applicant, &storedReason); err != nil || records != 1 || applicant != "alice" || storedReason != stored.Reason {
		t.Fatalf("unexpected persisted requests: %d %q %q (%v)", records, applicant, storedReason, err)
	}
	if _, after := send("GET", "/api/v1/workspaces/default", "alice", "", "", "", 200); after != before {
		t.Fatalf("workspace changed after registration: %s", after)
	}
	if got, ready := service.Ready(t.Context(), "alice", "alice-work"); !ready || got != binding {
		t.Fatalf("original workspace binding is unavailable: %+v", got)
	}
	const destroy = "/api/v1/ops/workspaces/alice-work/destroy"
	destroyBody := fmt.Sprintf(`{"confirmationId":%q,"reason":"retire old data"}`, confirmation.ID)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	send("POST", destroy, "", portal.URL, "destroy", destroyBody, 401)
	send("POST", destroy, "alice", portal.URL, "destroy", destroyBody, 403)
	send("POST", destroy, "operator", "https://foreign.example", "destroy", destroyBody, 403)
	send("POST", destroy, "operator", portal.URL, "", destroyBody, 400)
	send("POST", destroy, "reviewer", portal.URL, "destroy", destroyBody, 409) // still writable

	const exitPath = "/api/v1/ops/members/alice/exit"
	send("POST", exitPath, "alice", portal.URL, "exit", reason, 403)
	send("POST", exitPath, "operator", portal.URL, "exit", "{}", 400)
	var rejectedPersisted bool
	if err := db.QueryRow("SELECT EXISTS (SELECT FROM workspace_member_exit WHERE member_id = 'alice')").Scan(&rejectedPersisted); err != nil || rejectedPersisted {
		t.Fatalf("rejected exit persisted: %v (%v)", rejectedPersisted, err)
	}
	if err := service.advanceClose(t.Context(), stopFunc(func(context.Context, environment.StopTarget) (environment.StopState, error) {
		t.Fatal("rejected exit reached stop provider")
		return environment.StopReleased, nil
	}), time.Second); err != nil {
		t.Fatal(err)
	}
	exitLocation, _ := send("POST", "/api/v1/ops/members/alice/exit", "operator", portal.URL, "exit", reason, 202)
	if err := service.advanceClose(t.Context(), stopFunc(func(_ context.Context, target environment.StopTarget) (environment.StopState, error) {
		if target.WorkspaceID != "alice-work" || target.Volume != "original" {
			t.Fatalf("stop targeted the wrong binding: %+v", target)
		}
		return environment.StopReleased, nil
	}), time.Second); err != nil {
		t.Fatal(err)
	}
	_, retained := send("GET", exitLocation, "operator", "", "", "", 200)
	if !strings.Contains(retained, `"retrievalChannel":"organization_ticket"`) {
		t.Fatalf("release did not establish retention: %s", retained)
	}

	send("POST", destroy, "operator", portal.URL, "destroy", strings.Replace(destroyBody, "retire old data", "", 1), 400)
	send("POST", destroy, "operator", portal.URL, "destroy", reason, 400)
	if err := db.QueryRow("SELECT EXISTS (SELECT FROM workspace_destruction_operation WHERE workspace_id = 'alice-work')").Scan(&rejectedPersisted); err != nil || rejectedPersisted {
		t.Fatalf("rejected destruction persisted: %v (%v)", rejectedPersisted, err)
	}
	probe := &destructionTestProvider{}
	service.Destroyer = probe
	if err := service.advanceDestruction(t.Context()); err != nil || probe.prepares != 0 || probe.attempts != 0 {
		t.Fatalf("rejected destruction reached provider: %+v (%v)", probe, err)
	}
	send("POST", strings.Replace(destroy, "alice-work", "bob-work", 1), "operator", portal.URL, "destroy", destroyBody, 409)
	exec("UPDATE workspace_destruction_confirmation SET expires_at = now() - interval '1 second' WHERE confirmation_id = $1", confirmation.ID)
	send("POST", destroy, "reviewer", portal.URL, "destroy", destroyBody, 409)
	_, renewed := send("POST", confirmations, "operator", portal.URL, "", input, 201)
	var active destructionConfirmation
	if err := json.Unmarshal([]byte(renewed), &active); err != nil || active.ID == "" {
		t.Fatalf("invalid renewed confirmation: %s (%v)", renewed, err)
	}
	destroyBody = strings.Replace(destroyBody, confirmation.ID, active.ID, 1)
	exec("UPDATE default_workspace SET version = 'new-binding' WHERE workspace_id = 'alice-work'")
	// Use a distinct executor so self-approval cannot explain the conflict.
	send("POST", destroy, "reviewer", portal.URL, "destroy", destroyBody, 409)
	if err := db.QueryRow("SELECT count(*) FROM workspace_destruction_operation WHERE workspace_id = 'alice-work'").Scan(&records); err != nil || records != 0 {
		t.Fatalf("changed binding left %d destruction operations: %v", records, err)
	}
	exec("UPDATE default_workspace SET version = 'version' WHERE workspace_id = 'alice-work'")

	// A valid confirmation and released volume are insufficient for self-approval.
	send("POST", destroy, "operator", portal.URL, "destroy", destroyBody, 409)
	_, second := send("POST", confirmations, "reviewer", portal.URL, "", input, 201)
	var reviewed destructionConfirmation
	if err := json.Unmarshal([]byte(second), &reviewed); err != nil || reviewed.ID == "" {
		t.Fatal("second operator confirmation missing")
	}
	destroyBody = strings.Replace(destroyBody, active.ID, reviewed.ID, 1)
	operationLocation, accepted := send("POST", destroy, "operator", portal.URL, "destroy", destroyBody, 202)
	var operation destructionResult
	if err := json.Unmarshal([]byte(accepted), &operation); err != nil ||
		operation.ID == "" || operationLocation != "/api/v1/operations/"+operation.ID ||
		operation.Kind != "destroy" || operation.Status != "accepted" || operation.WorkspaceState != "destruction_locked" ||
		operation.OnlineDeletion != "pending_confirmation" || operation.StorageReclamation != "pending_confirmation" ||
		operation.BackupState != "pending_confirmation" {
		t.Fatalf("invalid destruction operation: %s (%v)", accepted, err)
	}
	if _, read := send("GET", operationLocation, "operator", "", "", "", 200); read != accepted {
		t.Fatalf("query changed the operation: %s", read)
	}
	send("GET", operationLocation, "bob", "", "", "", 404)
	send("GET", operationLocation, "", "", "", "", 401)
	_, locked := send("GET", exitLocation, "operator", "", "", "", 200)
	if !strings.Contains(locked, `"workspaceState":"destruction_locked"`) || strings.Contains(locked, "retrievalChannel") {
		t.Fatalf("locked workspace still advertises retrieval: %s", locked)
	}
	exec("UPDATE workspace_destruction_confirmation SET expires_at = now() - interval '1 second' WHERE confirmation_id = $1", reviewed.ID)
	if loc, replay := send("POST", destroy, "operator", portal.URL, "destroy", destroyBody, 202); loc != operationLocation || replay != accepted {
		t.Fatalf("retry changed the accepted operation: %s %s", loc, replay)
	}
	send("POST", destroy, "operator", portal.URL, "other-key", destroyBody, 409)
	send("POST", destroy, "operator", portal.URL, "destroy", strings.Replace(destroyBody, "old", "other", 1), 409)
	if err := db.QueryRow(`SELECT count(*) = 1 AND bool_and(d.confirmation_id = $1
 AND d.actor_id = 'operator' AND w.volume = 'original' AND w.version = 'version')
 FROM workspace_destruction_operation d JOIN default_workspace w USING (workspace_id)`, reviewed.ID).
		Scan(&persisted); err != nil || !persisted {
		t.Fatalf("unexpected persisted operation or binding: %v (%v)", persisted, err)
	}

	tick := func() {
		t.Helper()
		exec("UPDATE workspace_destruction_operation SET next_attempt_at = now()")
		if err := service.advanceDestruction(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	// A persisted historical retrieval without cleanup evidence blocks all
	// provider activity, regardless of whether the Provider reports no Pods.
	exec(`INSERT INTO workspace_retrieval_operation
 (workspace_id,exit_operation_id,close_operation_id,volume,actor_id,idempotency_key,
 ticket_id,claimant_verification_ref,relative_path,reason,accepted_at)
 SELECT workspace_id,operation_id,close_operation_id,'original','operator','retrieve',
 'ticket','verified','document','test',now() FROM workspace_member_exit`)
	tick()
	if probe.prepares != 0 || probe.attempts != 0 {
		t.Fatal("unconfirmed retrieval reached the destroyer")
	}
	exec(`ALTER TABLE workspace_retrieval_operation
 ADD COLUMN IF NOT EXISTS execution_status text,
 ADD COLUMN IF NOT EXISTS cleanup_status text,
 ADD COLUMN IF NOT EXISTS finished_at timestamptz,
 ADD COLUMN IF NOT EXISTS staging_bytes bytea,
 ADD COLUMN IF NOT EXISTS job_uid text`)
	for _, update := range []string{
		"execution_status = 'running', cleanup_status = 'pending_confirmation'",
		"execution_status = 'cleanup_pending', cleanup_status = 'pending_confirmation', job_uid = 'reader'",
		"execution_status = 'extracted', cleanup_status = 'confirmed', finished_at = now(), staging_bytes = 'copy'",
	} {
		exec("UPDATE workspace_retrieval_operation SET " + update)
		tick()
		if probe.prepares != 0 || probe.attempts != 0 {
			t.Fatalf("unsafe retrieval state reached deletion: %s", update)
		}
	}
	exec("UPDATE workspace_retrieval_operation SET staging_bytes = NULL")
	exec("UPDATE default_workspace SET version = 'different' WHERE workspace_id = 'alice-work'")
	tick()
	if probe.prepares != 0 {
		t.Fatal("changed binding reached the destroyer")
	}
	exec("UPDATE default_workspace SET version = 'version' WHERE workspace_id = 'alice-work'")
	retrievalTx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer retrievalTx.Rollback()
	if _, err := retrievalTx.Exec(`SELECT 1 FROM default_workspace WHERE workspace_id = 'alice-work' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	tick()
	if probe.prepares != 0 {
		t.Fatal("destruction advanced while the retrieval Workspace lock was held")
	}
	if err := retrievalTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	tick()
	if probe.prepares != 1 || probe.attempts != 0 {
		t.Fatal("deletion started before committing the original CSI target")
	}
	tick()
	if _, read := send("GET", operationLocation, "operator", "", "", "", 200); read != accepted {
		t.Fatalf("ambiguous submission advanced HTTP state: %s", read)
	}
	tick()
	_, confirmed := send("GET", operationLocation, "operator", "", "", "", 200)
	if err := json.Unmarshal([]byte(confirmed), &operation); err != nil || operation.OnlineDeletion != "confirmed" ||
		operation.Status != "succeeded" || operation.WorkspaceState != "destroyed" || operation.StorageReclamation != "pending_confirmation" ||
		operation.CapacityRecovery != "pending_confirmation" || operation.BackupState != "pending_confirmation" ||
		probe.prepares != 1 || probe.attempts != 2 || probe.target.OperationID != operation.ID {
		t.Fatalf("retry failed to resolve the original operation: %s (%v)", confirmed, err)
	}
	tick()
	_, reclaimed := send("GET", operationLocation, "operator", "", "", "", 200)
	if !strings.Contains(reclaimed, `"storageReclamation":"confirmed"`) ||
		!strings.Contains(reclaimed, `"capacityRecovery":"pending_confirmation"`) {
		t.Fatalf("CSI receipt changed an unrelated status: %s", reclaimed)
	}
	_, disposed := send("GET", exitLocation, "operator", "", "", "", 200)
	if !strings.Contains(disposed, `"workspaceState":"destroyed"`) || strings.Contains(disposed, "retrievalChannel") {
		t.Fatalf("exit status did not reflect online deletion: %s", disposed)
	}
	tick()
	if _, read := send("GET", operationLocation, "operator", "", "", "", 200); read != reclaimed {
		t.Fatalf("capacity evidence for another CSI event changed the original operation: %s", read)
	}
	tick()
	_, recovered := send("GET", operationLocation, "operator", "", "", "", 200)
	if !strings.Contains(recovered, `"capacityRecovery":"confirmed"`) ||
		!strings.Contains(recovered, `"capacityRecoveryBasis":"hostpath_allocation_released"`) ||
		!strings.Contains(recovered, `"backupState":"pending_confirmation"`) {
		t.Fatalf("delayed capacity evidence not reflected: %s", recovered)
	}
	tick()
	if probe.attempts != 5 {
		t.Fatal("confirmed capacity was processed again")
	}
	if loc, replay := send("POST", destroy, "operator", portal.URL, "destroy", destroyBody, 202); loc != operationLocation || replay != recovered {
		t.Fatalf("replay did not return the same operation and result: %s %s", loc, replay)
	}

	// Restore membership in the test to distinguish the durable lock from revocation.
	exec("DELETE FROM workspace_retrieval_operation; DELETE FROM workspace_member_exit WHERE member_id = 'alice'; DELETE FROM bento_member_revocations WHERE member_id = 'alice'")
	if _, err := service.acceptOpen(t.Context(), "alice", "reopen"); !errors.Is(err, errReopenConflict) {
		t.Fatalf("destruction lock allowed reopen: %v", err)
	}
	if _, ready := service.Ready(t.Context(), "alice", "alice-work"); ready {
		t.Fatal("destruction lock allowed gateway access")
	}
	checkBackup := func(state, timestamp string) {
		t.Helper()
		for _, target := range []struct{ path, member string }{
			{operationLocation, "operator"}, {location, "operator"}, {location, "alice"},
		} {
			_, body := send("GET", target.path, target.member, "", "", "", 200)
			if !strings.Contains(body, `"backupState":"`+state+`"`) ||
				!strings.Contains(body, `"onlineDeletion":"confirmed"`) ||
				(timestamp != "" && !strings.Contains(body, `"`+timestamp+`":`)) {
				t.Fatalf("unexpected disposition: %s", body)
			}
		}
	}
	exec(`INSERT INTO bento_login_sessions VALUES ($1,'alice',now() + interval '1 hour') ON CONFLICT DO NOTHING`,
		fmt.Sprintf("%x", sha256.Sum256([]byte("alice-token"))))
	exec(`INSERT INTO workspace_destruction_backup (operation_id, retain_until, next_due)
 VALUES ($1, now() + interval '2 hours', now() + interval '1 hour')`, operation.ID)
	checkBackup("retained", "backupRetainUntil")
	exec(`UPDATE workspace_destruction_backup SET next_due = now() - interval '1 hour' WHERE operation_id = $1`, operation.ID)
	checkBackup("pending_confirmation", "")
	exec(`UPDATE workspace_destruction_backup SET retain_until = NULL, next_due = NULL, disposed_at = now() WHERE operation_id = $1`, operation.ID)
	checkBackup("expired_disposed", "backupDisposedAt")
	exec(`DELETE FROM bento_login_sessions WHERE member_id = 'alice'`)
	exec("INSERT INTO bento_member_revocations (member_id, revoked_at) VALUES ('operator', now())")
	send("POST", confirmations, "operator", portal.URL, "", input, 401)
	send("POST", destroy, "operator", portal.URL, "destroy", destroyBody, 401)
	send("GET", operationLocation, "operator", "", "", "", 401)
	send("POST", requests, "alice", portal.URL, "new-key", reason, 401)
	send("GET", location, "alice", "", "", "", 401)
}

type destructionTestProvider struct {
	prepares, attempts int
	target             environment.DestructionTarget
}

func (p *destructionTestProvider) PrepareDestruction(_ context.Context, stop environment.StopTarget, id string) (environment.DestructionTarget, error) {
	p.prepares++
	p.target = environment.DestructionTarget{Released: stop, OperationID: id, VolumeHandle: "original-handle", RetrievalsDrained: true}
	return p.target, nil
}

func (p *destructionTestProvider) Destroy(_ context.Context, target environment.DestructionTarget) (environment.DestructionResult, error) {
	p.attempts++
	if target != p.target || target.Released.Volume != "original" {
		return environment.DestructionResult{}, errors.New("target changed")
	}
	if p.attempts == 1 {
		return environment.DestructionResult{}, environment.ErrDestructionSubmissionUnconfirmed
	}
	result := environment.DestructionResult{OnlineDeletion: environment.DestructionConfirmed}
	if p.attempts >= 3 {
		result.StorageReclamation = environment.DestructionConfirmed
		result.StorageReceipt = environment.CSIReclamationReceipt{OperationID: target.OperationID, EventID: "receipt"}
	}
	if p.attempts >= 4 {
		if p.attempts == 4 {
			result.StorageReceipt.EventID = "different-receipt"
		}
		result.CapacityRecovery = environment.DestructionConfirmed
		result.CapacityRecoveryKey = "original-credit"
		result.CapacityReceipt = environment.CapacityRecoveryReceipt{
			Basis: environment.HostPathAllocationReleased, CSIEventID: result.StorageReceipt.EventID, ObservedAt: time.Now().UTC(),
		}
	}
	return result, nil
}
