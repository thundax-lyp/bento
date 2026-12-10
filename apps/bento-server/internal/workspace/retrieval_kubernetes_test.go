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
	execSQL(`INSERT INTO bento_member_revocations VALUES ($1,now())`, binding.MemberID)
	execSQL(`INSERT INTO workspace_member_exit
 (operation_id, member_id, actor_id, reason, idempotency_key, workspace_id, close_operation_id, retain_until)
 VALUES ('exit',$1,'operator','departed','exit',$2,$3,$4)`, binding.MemberID, binding.WorkspaceID, binding.OperationID, fixture.RetainUntil)
	execSQL(`INSERT INTO bento_login_sessions VALUES ($1,'operator',now() + interval '10 minutes')`,
		fmt.Sprintf("%x", sha256.Sum256([]byte("operator-token"))))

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
	service := Service{DB: db, ExitSession: identity.FromRequest, Operators: map[string]bool{"operator": true},
		VerifyRetained: provider.VerifyRetainedVolume, Retrier: ret}
	service.Register(mux, func(r *http.Request) (string, bool) {
		session, ok := identity.FromRequest(r)
		return session.MemberID, ok
	})
	const content = "retained workspace data across a verified release"
	request := func(method, path, body string, expected int) (string, retrievalResult) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, portal.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: "operator-token"})
		req.Header.Set("Origin", portal.URL)
		req.Header.Set("Idempotency-Key", "fixture")
		response, err := portal.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != expected || strings.Contains(string(data), content) {
			t.Fatalf("%s response status %d, read error %v", method, response.StatusCode, err)
		}
		var result retrievalResult
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		return response.Header.Get("Location"), result
	}
	path := "/api/v1/ops/workspaces/" + binding.WorkspaceID + "/retrievals"
	location, receipt := request("POST", path,
		fmt.Sprintf(`{"ticketId":"T-42","claimantVerificationRef":"V-7","relativePath":%q,"reason":"approved test file"}`, fixture.RelativePath), 202)
	if receipt.Status != "accepted" || location != "/api/v1/operations/"+receipt.ID {
		t.Fatal("invalid acceptance receipt")
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		service.RunRetrievalOperations(ctx)
	}()
	defer func() {
		cancel()
		<-workerDone
	}()
	for {
		_, state := request("GET", location, "", 200)
		switch state.Status {
		case "extracted":
			var job, digest, actor, volume string
			var data []byte
			err := db.QueryRowContext(ctx, `SELECT job_uid, staging_sha256, staging_bytes, actor_id, volume
 FROM workspace_retrieval_operation WHERE operation_id = $1`, receipt.ID).
				Scan(&job, &digest, &data, &actor, &volume)
			if err != nil || job == "" || digest != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) ||
				string(data) != content || actor != "operator" || volume != binding.Volume ||
				state.Cleanup != "confirmed" || state.Staged == nil || !*state.Staged || state.FinishedAt == nil {
				t.Fatalf("extraction, cleanup or audit verification failed: %v", err)
			}
			t.Logf("verified original PVC bytes SHA-256 %s and confirmed cleanup for Job UID %s", digest, job)
			return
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
}
