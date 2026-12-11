package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

// TestKubernetesStopWithLocalCSI provisions and releases the original PVC before
// invoking this test against the released binding and restricted Runner.
func TestRetrievalKubernetesHTTP(t *testing.T) {
	raw := os.Getenv("BENTO_RETRIEVAL_HTTP_TEST_TARGET")
	if raw == "" {
		t.Skip("requires the released PVC fixture from TestKubernetesStopWithLocalCSI")
	}
	var fixture environment.RetrievalTarget
	if err := json.Unmarshal([]byte(raw), &fixture); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	db := workspaceTestDB(t)
	binding := fixture.Released
	execSQL := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	execSQL(Schema)
	execSQL(`INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, released)
 VALUES ($1,$2,'open',$3,$4,$5,$6,$7,true)`, binding.MemberID, binding.WorkspaceID,
		binding.Key, binding.Template, binding.Volume, binding.Instance, binding.BindingVersion)
	execSQL(`INSERT INTO workspace_close_operation
 (operation_id, workspace_id, idempotency_key, kind, status, member_id, allocation_key, template, instance, binding_version, volume)
 VALUES ($1,$2,'stop','stop','succeeded',$3,$4,$5,$6,$7,$8)`, binding.OperationID,
		binding.WorkspaceID, binding.MemberID, binding.Key, binding.Template, binding.Instance, binding.BindingVersion, binding.Volume)
	execSQL(`INSERT INTO bento_member_admissions (issuer, subject, member_id, reason, actor_id)
 VALUES ('fixture','operator','operator','operator fixture',''), ('fixture','member',$1,'member fixture','')`, binding.MemberID)
	execSQL(`SELECT bento_set_member_role('operator','operator','test grant')`)
	for member, token := range map[string]string{"operator": "operator-token", binding.MemberID: "member-token"} {
		execSQL(`INSERT INTO bento_login_sessions VALUES ($1,$2,now() + interval '10 minutes')`,
			fmt.Sprintf("%x", sha256.Sum256([]byte(token))), member)
	}

	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": "http://" + r.Host})
	}))
	defer issuer.Close()
	mux := http.NewServeMux()
	portal := httptest.NewTLSServer(mux)
	defer portal.Close()
	identity, err := auth.New(ctx, issuer.URL, "test", "", portal.URL, nil, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider := environment.Kubernetes{Kubeconfig: os.Getenv("BENTO_STOP_TEST_KUBECONFIG"), Context: "default", Namespace: "bento-sandbox"}
	runner := provider
	runner.Kubeconfig = os.Getenv("BENTO_RETRIEVAL_TEST_KUBECONFIG")
	ret := environment.KubernetesRetrier{Provider: provider, Runner: runner, Image: os.Getenv("BENTO_STOP_TEST_IMAGE")}
	if err := ret.VerifyRunnerIdentity(ctx); err != nil {
		t.Fatal(err)
	}
	service := Service{DB: db, ExitSession: identity.FromRequest, SharedRoles: true, Retention: time.Hour,
		KnownMember:    identity.KnowsMember,
		VerifyRetained: provider.VerifyRetainedVolume, Retrier: ret,
		Destroyer: environment.KubernetesDestroyer{Provider: provider}}
	service.Register(mux, identity.ReadSession)
	const content = "retained workspace data across a verified release"
	request := func(method, path, token, key, body string, expected int) (http.Header, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, portal.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: token})
		req.Header.Set("Origin", portal.URL)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		response, err := portal.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil || response.TLS == nil || response.StatusCode != expected {
			t.Fatalf("%s %s: got %d, want %d, TLS %t, read error %v", method, path, response.StatusCode, expected, response.TLS != nil, err)
		}
		return response.Header, string(data)
	}
	decode := func(body string, result any) {
		t.Helper()
		if err := json.Unmarshal([]byte(body), result); err != nil {
			t.Fatal(err)
		}
	}
	operator := func(method, path, key, body string, expected int) (http.Header, string) {
		t.Helper()
		return request(method, path, "operator-token", key, body, expected)
	}
	workspacePath := "/api/v1/workspaces/" + binding.WorkspaceID
	opsPath := "/api/v1/ops/workspaces/" + binding.WorkspaceID
	_, body := request("POST", workspacePath+"/destruction-requests", "member-token", "request",
		`{"reason":"isolated retirement request"}`, 201)
	var application destructionRequest
	decode(body, &application)
	exitHeaders, body := operator("POST", "/api/v1/ops/members/"+binding.MemberID+"/exit", "exit",
		`{"reason":"isolated exit"}`, 202)
	var exit exitResult
	decode(body, &exit)
	if application.ID == "" || exit.ID == "" || !exit.WriteReleased || exit.WorkspaceState != "retained" ||
		exit.RetainUntil == nil || !exit.RetainUntil.After(time.Now()) {
		t.Fatal("normal application and exit did not establish a released, retained workspace")
	}
	exitLocation := exitHeaders.Get("Location")
	path := opsPath + "/retrievals"
	authorization := fmt.Sprintf(`{"ticketId":"T-42","claimantVerificationRef":"V-7","relativePath":%q,"reason":"approved test file"}`, fixture.RelativePath)
	headers, body := operator("POST", path, "retrieval", authorization, 202)
	var receipt retrievalResult
	decode(body, &receipt)
	location := headers.Get("Location")
	if receipt.ID == "" || receipt.Status != "accepted" || location != "/api/v1/operations/"+receipt.ID {
		t.Fatal("invalid acceptance receipt")
	}
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		service.RunRetrievalOperations(workerCtx)
	}()
	defer func() {
		stopWorker()
		<-workerDone
	}()
waitForExtraction:
	for {
		_, body := operator("GET", location, "", "", 200)
		var state retrievalResult
		decode(body, &state)
		switch state.Status {
		case "extracted":
			var job, digest, actor, volume, ticket, claimant, relativePath, releaseID, exitID string
			var data []byte
			err := db.QueryRowContext(ctx, `SELECT job_uid, staging_sha256, staging_bytes, actor_id, volume,
 ticket_id, claimant_verification_ref, relative_path, close_operation_id, exit_operation_id
 FROM workspace_retrieval_operation WHERE operation_id = $1`, receipt.ID).
				Scan(&job, &digest, &data, &actor, &volume, &ticket, &claimant, &relativePath, &releaseID, &exitID)
			if err != nil || job == "" || digest != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) ||
				string(data) != content || actor != "operator" || volume != binding.Volume ||
				ticket != "T-42" || claimant != "V-7" || relativePath != fixture.RelativePath ||
				releaseID != binding.OperationID || exitID != exit.ID || strings.Contains(body, content) ||
				state.Cleanup != "confirmed" || state.Staged == nil || !*state.Staged || state.FinishedAt == nil {
				t.Fatalf("extraction, cleanup or audit verification failed: %v", err)
			}
			t.Logf("original PVC/PV %s, extracted SHA-256 %s, cleanup confirmed for Job UID %s", volume, digest, job)
			break waitForExtraction
		case "accepted", "running":
		default:
			t.Fatalf("unexpected operation state %s, cleanup %s", state.Status, state.Cleanup)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}

	// Keep staging intact so expiry and the destruction lock each have to deny the claim.
	stopWorker()
	<-workerDone

	checkNoJobs := func() {
		t.Helper()
		output, err := exec.CommandContext(ctx, "kubectl", "--kubeconfig", provider.Kubeconfig,
			"--context", provider.Context, "-n", provider.Namespace, "get", "job,pod",
			"-l", "bento-retrieval", "-o", "name").Output()
		if err != nil || len(output) != 0 {
			t.Fatalf("expected no retrieval Jobs or Pods: %s (%v)", output, err)
		}
	}
	checkNoJobs()
	const claimInput = `{"ticketId":"T-42","claimantVerificationRef":"V-7"}`
	claim := func(key, input string, expected int, outcome string) {
		t.Helper()
		headers, body := operator("POST", "/api/v1/ops/retrievals/"+receipt.ID+"/claims", key, input, expected)
		if expected == 200 {
			if body != content || headers.Get("Content-Disposition") != "attachment; filename="+fixture.RelativePath {
				t.Fatal("HTTPS claim returned different bytes or attachment name")
			}
		} else if body != "" || headers.Get("Content-Disposition") != "" {
			t.Fatalf("%s denial returned a body or attachment", key)
		}
		auditPath := headers.Get("Location")
		if auditPath == "" {
			t.Fatalf("%s did not return an audit location", key)
		}
		_, body = operator("GET", auditPath, "", "", 200)
		var audit struct {
			ActorID, OperationID, Outcome, ExternalHandoff string
			AuthorizedAt                                   *time.Time
		}
		decode(body, &audit)
		if audit.ActorID != "operator" || audit.OperationID != receipt.ID || audit.Outcome != outcome ||
			audit.ExternalHandoff != "unconfirmed" || (audit.AuthorizedAt != nil) != (expected == 200) ||
			strings.Contains(body, content) || strings.Contains(body, "V-7") {
			t.Fatalf("unexpected HTTPS claim audit for %s: %+v", key, audit)
		}
		t.Logf("%s: HTTP %d, audit %s", key, expected, outcome)
	}
	claim("mismatched-claimant", strings.Replace(claimInput, "V-7", "V-other", 1), 409, "eligibility_denied")
	claim("authorized-claim", claimInput, 200, "server_write_completed")

	checkExitState := func(want string) {
		t.Helper()
		_, body := operator("GET", exitLocation, "", "", 200)
		var state exitResult
		decode(body, &state)
		if state.ID != exit.ID || state.WorkspaceState != want || !state.WriteReleased {
			t.Fatalf("want exit state %s, got %+v", want, state)
		}
	}
	// Move only the isolated exit's deadline so the same extracted file can
	// exercise expiry and then the independent destruction lock.
	execSQL(`UPDATE workspace_member_exit SET retain_until = clock_timestamp() - interval '1 second' WHERE operation_id = $1`, exit.ID)
	checkExitState("retention_expired")
	claim("expired", claimInput, 409, "eligibility_denied")
	operator("POST", path, "expired", authorization, 409)
	execSQL(`UPDATE workspace_member_exit SET retain_until = $2 WHERE operation_id = $1`, exit.ID, exit.RetainUntil)
	checkExitState("retained")

	_, body = operator("POST", opsPath+"/destruction-confirmations", "",
		fmt.Sprintf(`{"requestId":%q,"memberId":%q,"scope":"workspace_and_dsh","backupPolicy":"retain_separately"}`,
			application.ID, binding.MemberID), 201)
	var confirmation destructionConfirmation
	decode(body, &confirmation)
	destructionHeaders, body := operator("POST", opsPath+"/destroy", "destruction",
		fmt.Sprintf(`{"confirmationId":%q,"reason":"isolated retirement"}`, confirmation.ID), 202)
	var destruction destructionResult
	decode(body, &destruction)
	if confirmation.ID == "" || destruction.ID == "" || destructionHeaders.Get("Location") != "/api/v1/operations/"+destruction.ID {
		t.Fatal("invalid destruction acceptance receipt")
	}
	checkExitState("destruction_locked")
	claim("destruction-locked", claimInput, 409, "eligibility_denied")
	operator("POST", path, "destruction-locked", authorization, 409)
	var operations int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM workspace_retrieval_operation WHERE workspace_id = $1`,
		binding.WorkspaceID).Scan(&operations); err != nil || operations != 1 {
		t.Fatalf("denied requests created retrieval operations: count=%d (%v)", operations, err)
	}
	checkNoJobs()
}
