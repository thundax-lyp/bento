package server

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testWorkspaceDisposition(t *testing.T, db *sql.DB, server *httptest.Server,
	operator, member, revoked *http.Client, operatorID, owner, workspace string, pendingDestruction func()) {
	t.Helper()
	get := func(client *http.Client, path string, want int) string {
		t.Helper()
		resp, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want || resp.TLS == nil || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s: status=%d cache=%q TLS=%t body=%s err=%v",
				path, resp.StatusCode, resp.Header.Get("Cache-Control"), resp.TLS != nil, data, err)
		}
		return string(data)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/ops/workspaces/" + workspace + "/disposition"
	const page = "/ops/disposition"
	if !strings.Contains(get(operator, "/", 200), `href="/ops/disposition"`) ||
		strings.Contains(get(member, "/", 200), `href="/ops/disposition"`) ||
		!strings.Contains(get(operator, page, 200), "Workspace 处置查询") {
		t.Fatal("门户运营入口可见性错误")
	}
	// Each persisted reason is distinct so the audit index must associate it
	// with the correct operation, without substituting the applicant's reason.
	const (
		exitReason      = "departed"
		retrievalReason = "approved retrieval"
		destroyReason   = "approved destruction"
		requestReason   = "requested retirement"
	)
	checkRedacted := func(data string, values ...string) {
		t.Helper()
		for _, value := range values {
			if strings.Contains(data, value) {
				t.Fatalf("处置响应披露了 %q", value)
			}
		}
	}
	secrets := []string{"private.txt", "claimant-private", "ticket-private", "upstream.test", "receipt-private", requestReason}
	getDenied := func(client *http.Client, path string, status int) {
		t.Helper()
		data := get(client, path, status)
		checkRedacted(data, secrets...)
		checkRedacted(data, exitReason, retrievalReason, destroyReason, `"reason"`)
	}
	get(member, page, 403)
	get(operator, "/api/v1/ops/workspaces/unknown/disposition", 404)

	type state struct {
		WorkspaceID, MemberID, WorkspaceState string
		LastObservedAt                        *string
		Binding                               struct{ Status, Volume, Instance, BindingVersion string }
		Exit, Destruction                     map[string]any
		Operations                            []struct{ OperationID, Kind, ActorID, Reason string }
	}
	check := func(wantState string) state {
		t.Helper()
		data := get(operator, path, 200)
		checkRedacted(data, secrets...)
		var result state
		if err := json.Unmarshal([]byte(data), &result); err != nil ||
			result.WorkspaceID != workspace || result.MemberID != owner || result.WorkspaceState != wantState {
			t.Fatalf("处置查询结果错误: %s, %v", data, err)
		}
		return result
	}
	pending := check("closing")
	if pending.Binding.Status != "recorded" || pending.Binding.Volume != "test-volume" ||
		pending.Binding.Instance != "test-instance" || pending.Binding.BindingVersion != "1" ||
		pending.LastObservedAt != nil || pending.Exit["writeReleased"] != false ||
		pending.Exit["status"] != "pending_confirmation" || pending.Destruction != nil {
		t.Fatalf("退出待确认结果错误: %+v", pending)
	}

	// Persist a matching close result and historical disposition records. The HTTPS
	// fixture runs the production router with OIDC sessions and no workers.
	exec(`UPDATE workspace_close_operation SET status = 'succeeded'
 WHERE operation_id = (SELECT close_operation_id FROM workspace_member_exit WHERE workspace_id = $1)`, workspace)
	exec(`UPDATE default_workspace SET closing = false, released = true WHERE workspace_id = $1`, workspace)
	retained := check("retained")
	if retained.LastObservedAt != nil || retained.Exit["writeReleased"] != true || retained.Exit["retainUntil"] == nil || len(retained.Operations) != 1 {
		t.Fatalf("保留状态错误: %+v", retained)
	}
	exec(`INSERT INTO workspace_retrieval_operation (workspace_id, exit_operation_id, close_operation_id, volume,
 actor_id, idempotency_key, ticket_id, claimant_verification_ref, relative_path, reason, accepted_at)
 SELECT e.workspace_id, e.operation_id, e.close_operation_id, w.volume, $2, 'retrieval', 'ticket-private',
 'claimant-private', 'private.txt', $3, clock_timestamp()
 FROM workspace_member_exit e JOIN default_workspace w USING (workspace_id) WHERE e.workspace_id = $1`, workspace, operatorID, retrievalReason)
	exec(`WITH request AS (
 INSERT INTO workspace_destruction_request (workspace_id, applicant_id, reason, idempotency_key)
 SELECT workspace_id, member_id, $3, 'request' FROM default_workspace WHERE workspace_id = $1
 RETURNING request_id
), confirmation AS (
 INSERT INTO workspace_destruction_confirmation (request_id, workspace_id, member_id, actor_id, allocation_key,
 template, instance, binding_version, volume, scope, backup_policy, created_at, expires_at)
 SELECT request_id, workspace_id, member_id, $2, allocation_key, template, instance, version, volume,
 'workspace_and_dsh', 'retain_separately', now(), now() + interval '5 minutes'
 FROM request CROSS JOIN default_workspace WHERE workspace_id = $1 RETURNING confirmation_id
)
 INSERT INTO workspace_destruction_operation (workspace_id, confirmation_id, actor_id, idempotency_key, reason)
 SELECT $1, confirmation_id, $2, 'destroy', $4 FROM confirmation`, workspace, operatorID, requestReason, destroyReason)

	checkDestruction := func(wantState, online, csi string, observed *string) state {
		t.Helper()
		result := check(wantState)
		if observed != nil && result.LastObservedAt != nil {
			instant, err := time.Parse(time.RFC3339, *result.LastObservedAt)
			if err != nil || instant.UTC().Format(time.RFC3339Nano) != *observed {
				t.Fatalf("观察时刻错误: got %s want %s", *result.LastObservedAt, *observed)
			}
		}
		if result.Destruction["onlineDeletion"] != online || result.Destruction["storageReclamation"] != csi ||
			result.Destruction["capacityRecovery"] != "pending_confirmation" ||
			result.Destruction["backupState"] != "pending_confirmation" ||
			(observed == nil && result.LastObservedAt != nil) ||
			(observed != nil && result.LastObservedAt == nil) ||
			result.Exit["workspaceState"] != wantState {
			t.Fatalf("销毁状态错误: %+v", result)
		}
		return result
	}
	checkDestruction("destruction_locked", "pending_confirmation", "pending_confirmation", nil)
	pendingDestruction()
	online, csi := "2026-01-01T01:00:00Z", "2026-01-01T01:02:00Z"
	exec(`UPDATE workspace_destruction_operation SET online_deleted_at = $2 WHERE workspace_id = $1`, workspace, online)
	checkDestruction("destroyed", "confirmed", "pending_confirmation", &online)
	exec(`UPDATE workspace_destruction_operation SET storage_receipt =
 jsonb_build_object('CompletedAt', $2::text, 'Source', 'receipt-private') WHERE workspace_id = $1`, workspace, csi)
	result := checkDestruction("destroyed", "confirmed", "confirmed", &csi)
	getDenied(member, path, 403)
	getDenied(revoked, path, 401)
	getDenied(server.Client(), path, 401)
	wantOperations := []struct{ kind, reason string }{
		{"exit", exitReason},
		{"retrieval", retrievalReason},
		{"destroy", destroyReason},
	}
	if len(result.Operations) != len(wantOperations) {
		t.Fatalf("操作列表错误: %+v", result.Operations)
	}
	for i, op := range result.Operations {
		if op.Kind != wantOperations[i].kind || op.Reason != wantOperations[i].reason || op.ActorID != operatorID || op.OperationID == "" {
			t.Fatalf("原操作索引错误: %+v", op)
		}
		originalPath := "/api/v1/operations/" + op.OperationID
		data := get(operator, originalPath, 200)
		var original map[string]any
		if err := json.Unmarshal([]byte(data), &original); err != nil ||
			original["operationId"] != op.OperationID || original["kind"] != op.Kind {
			t.Fatalf("原操作回读错误: %s, %v", data, err)
		}
		expected := map[string]map[string]any{"exit": result.Exit, "destroy": result.Destruction}[op.Kind]
		for key, value := range expected {
			if original[key] != value {
				t.Fatalf("查询与原操作 %s 的 %s 不一致", op.Kind, key)
			}
		}
		checkRedacted(data, secrets...)
		checkRedacted(data, exitReason, retrievalReason, destroyReason, `"reason"`)
		getDenied(member, originalPath, 404)
		getDenied(revoked, originalPath, 401)
		getDenied(server.Client(), originalPath, 401)
	}
}
