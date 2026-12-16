package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/gateway"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/testfixture"
)

func TestNodePartitionSingleWriterKubernetesHTTP(t *testing.T) {
	config := os.Getenv("BENTO_BEN0504_KUBECONFIG")
	if config == "" {
		t.Skip("requires the dedicated BEN-05-04 K3s cluster")
	}
	namespace := testfixture.Name(t, "ben0504")
	node := namespace + "-writer"
	healthy := namespace + "-healthy"
	api := namespace + "-api"
	receipts := namespace + "-evidence"
	const member = "partition-member"
	const summaryPath = "/api/v1/workspaces/default"
	const openPath = summaryPath + "/open"
	const proofPath = "/workspace/partition-proof.txt"

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	kube := environment.Kubernetes{Kubeconfig: config, Context: "default", Namespace: namespace,
		Template: "partition-fixture", Image: namespace + "-fixture:1", StorageClass: namespace + "-rwop",
		Capacity: "1Gi", AppDomain: "apps.example", Port: 3080}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", config, "--context", "default", "-n", namespace}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				t.Fatalf("kubectl %v: %v: %s", args, err, exit.Stderr)
			}
			t.Fatalf("kubectl %v: %v", args, err)
		}
		return string(out)
	}
	if got := run("get", "nodes", "-o", "jsonpath={.items[*].metadata.name}"); got != healthy+" "+node {
		t.Fatalf("requires both dedicated BEN-05-04 nodes, saw %q", got)
	}
	if os.Getenv("BENTO_WORKSPACE_TEST_DATABASE_URL") == "" {
		t.Fatal("requires an isolated PostgreSQL database")
	}
	docker := func(ctx context.Context, args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("Docker %s: %v: %s", args[0], err, out)
		}
		return strings.TrimSpace(string(out))
	}
	apiIP := docker(ctx, "inspect", "-f", "{{with index .NetworkSettings.Networks \""+namespace+"\"}}{{.IPAddress}}{{end}}", api)
	nodeIP := run("get", "node", node, "-o", "jsonpath={.status.addresses[?(@.type=='InternalIP')].address}")
	if net.ParseIP(apiIP).To4() == nil ||
		docker(ctx, "inspect", "-f", "{{with index .NetworkSettings.Networks \""+namespace+"\"}}{{.IPAddress}}{{end}}", node) != nodeIP {
		t.Fatal("Kubernetes writer must be the Docker node on the dedicated network")
	}
	wait := func(check func() bool) {
		t.Helper()
		for !check() {
			select {
			case <-ctx.Done():
				t.Fatal("timed out awaiting partition scenario")
			case <-time.After(time.Second):
			}
		}
	}

	probe := kube.ConfigMapFenceProbe(receipts)
	var fence environment.FenceEvidence
	kube.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
		raw, err := json.Marshal(target.StopTarget)
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
			"-e", "BENTO_KUBECONFIG=/tmp/ben0504-config", "-e", "BENTO_KUBE_CONTEXT=default",
			"-e", "BENTO_KUBE_NAMESPACE="+namespace, "-e", "BENTO_FENCE_EVIDENCE_NAMESPACE="+receipts,
			node, "/tmp/ben0504-fence")
		cmd.Stdin = bytes.NewReader(raw)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("fence observer: %v: %s", err, out)
			return environment.FenceEvidence{}, err
		}
		fence, err = probe(ctx, target)
		return fence, err
	}

	db := workspaceTestDB(t)
	for _, schema := range []string{Schema, gateway.Schema} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	operator := auth.Session{MemberID: "partition-operator", SessionID: "partition-operator-session"}
	memberSession := auth.Session{MemberID: member}
	if _, err := db.ExecContext(ctx, `INSERT INTO bento_login_sessions VALUES ($1,$2,now()+interval '10 minutes')`, operator.SessionID, operator.MemberID); err != nil {
		t.Fatal(err)
	}
	s := Service{DB: db, Provider: kube, Template: kube.Template, Retention: time.Hour,
		Operators:   map[string]bool{operator.MemberID: true},
		KnownMember: func(_ context.Context, _ *sql.Tx, id string) (bool, error) { return id == member, nil },
		ExitSession: func(r *http.Request) (auth.Session, bool) {
			return operator, r.Header.Get("X-Test-Operator") == "true"
		},
		VerifyRetained: kube.VerifyRetainedVolume,
	}
	proxy := &gateway.Gateway{
		PortalOrigin: "https://portal.example", Store: gateway.PostgresStore{DB: db},
		Identity: func(*http.Request) (gateway.Identity, bool) {
			return gateway.Identity{MemberID: member, SessionID: "reopen-session"}, true
		},
		Active: func(context.Context, gateway.Identity) bool { return true },
		Ready: func(ctx context.Context, member, workspace string) (gateway.Binding, bool) {
			b, ok := s.Ready(ctx, member, workspace)
			return gateway.Binding{Host: strings.TrimPrefix(b.AppURL, "https://"), BackendURL: b.Target,
				InstanceID: b.Instance, Version: b.Version, LaunchToken: b.LaunchToken}, ok
		},
	}
	s.CloseWorkspace = proxy.CloseWorkspace
	mux := http.NewServeMux()
	s.Register(mux, func(*http.Request) (auth.Session, error) {
		return memberSession, nil
	})
	mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", proxy.Access)
	send := func(method, path, key, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, "https://portal.example"+path, strings.NewReader(body))
		r.Header.Set("Origin", "https://portal.example")
		r.Header.Set("Idempotency-Key", key)
		if strings.HasPrefix(path, "/api/v1/ops/") {
			r.Header.Set("X-Test-Operator", "true")
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d %s, want %d", method, path, w.Code, w.Body, status)
		}
		return w
	}
	request := func(method, path, key string, status int) *httptest.ResponseRecorder {
		t.Helper()
		return send(method, path, key, "", status)
	}
	poll := func(location string) operation {
		t.Helper()
		if !strings.HasPrefix(location, "/api/v1/operations/") {
			t.Fatalf("invalid operation location %q", location)
		}
		var op operation
		if err := json.Unmarshal(request("GET", location, "", 200).Body.Bytes(), &op); err != nil || op.ID == "" {
			t.Fatalf("read operation: %+v %v", op, err)
		}
		return op
	}
	current := func() summary {
		t.Helper()
		var state summary
		if err := json.Unmarshal(request("GET", summaryPath, "", 200).Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	binding := func() record {
		t.Helper()
		r, err := s.load(ctx, member)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	initial := request("POST", openPath, "initial", 202).Header().Get("Location")
	wait(func() bool { return poll(initial).Status == "succeeded" && current().EnvironmentState == "ready" })
	old := binding()
	base := "/api/v1/workspaces/" + old.WorkspaceID
	request("POST", base+"/access", "", 200)
	pod := run("get", "pod", "-o", "jsonpath={.items[?(@.metadata.uid=='"+old.instance.String+"')].metadata.name}")
	claim := run("get", "pod", pod, "-o", "jsonpath={.spec.volumes[?(@.name=='workspace')].persistentVolumeClaim.claimName}")
	pv := run("get", "pvc", claim, "-o", "jsonpath={.spec.volumeName}")
	volume := func() string {
		return run("get", "pvc", claim, "-o", "jsonpath={.metadata.uid}") + "/" +
			run("get", "pv", pv, "-o", "jsonpath={.metadata.uid}")
	}
	if got := volume(); got != old.volume.String {
		t.Fatalf("stored binding differs from Kubernetes identities: %s", got)
	}
	payload := "retained bytes for " + old.WorkspaceID
	run("exec", pod, "-c", "dsh", "--", "sh", "-c", "printf '%s' \"$1\" > \"$2\"", "sh", payload, proofPath)
	before := sha256.Sum256([]byte(run("exec", pod, "-c", "dsh", "--", "cat", proofPath)))
	if before != sha256.Sum256([]byte(payload)) {
		t.Fatal("could not read back the original bytes")
	}

	var deletionRequest destructionRequest
	if err := json.Unmarshal(send("POST", base+"/destruction-requests", "deletion-request",
		`{"reason":"verify pending release blocks disposal"}`, 201).Body.Bytes(), &deletionRequest); err != nil || deletionRequest.ID == "" {
		t.Fatalf("create deletion request: %v", err)
	}
	if got := run("get", "pod", pod, "-o", "jsonpath={.spec.nodeName}"); got != node {
		t.Fatalf("writer scheduled on %q", got)
	}
	cri := func(args ...string) string {
		t.Helper()
		return docker(ctx, append([]string{"exec", node, "crictl", "--runtime-endpoint",
			"unix:///run/k3s/containerd/containerd.sock"}, args...)...)
	}
	oldContainer := cri("ps", "--label", "io.kubernetes.pod.uid="+old.instance.String, "--name", "dsh", "-q")
	if len(strings.Fields(oldContainer)) != 1 {
		t.Fatalf("expected one original CRI container, got %q", oldContainer)
	}

	// Keep the writer and its mount running. Cut only node-to-control-plane traffic.
	firewall := func(ctx context.Context, action string) {
		t.Helper()
		docker(ctx, "exec", node, "iptables", "-w", action, "OUTPUT", "-d", apiIP, "-p", "tcp", "--dport", "6443", "-j", "DROP")
	}
	firewall(ctx, "-I")
	partitioned := true
	t.Cleanup(func() {
		if partitioned {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			firewall(cleanupCtx, "-D")
		}
	})
	nodeReady := func(name string) string {
		return run("get", "node", name, "-o", "jsonpath={.status.conditions[?(@.type=='Ready')].status}")
	}
	wait(func() bool { return nodeReady(node) == "Unknown" })
	if nodeReady(healthy) != "True" {
		t.Fatal("control node unavailable during writer partition")
	}
	closeLocation := request("POST", base+"/release", "release", 202).Header().Get("Location")
	advanceClose := func() {
		t.Helper()
		if err := s.advanceClose(ctx, kube, 20*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	advanceClose()
	closed := poll(closeLocation)
	state := current()
	if closed.Status != "pending_confirmation" || state.EnvironmentState != "closing" ||
		state.AppURL != "" || state.CloseOperationID != closed.ID ||
		request("POST", base+"/release", "release", 202).Header().Get("Location") != closeLocation {
		t.Fatalf("original release should remain pending: %+v / %+v", closed, state)
	}
	request("POST", openPath, "early-reopen", 409)
	request("POST", base+"/access", "", 404)

	opsPath := "/api/v1/ops/workspaces/" + old.WorkspaceID
	exitLocation := send("POST", "/api/v1/ops/members/"+member+"/exit", "exit",
		`{"reason":"verify pending release blocks disposal"}`, 202).Header().Get("Location")
	exitID := strings.TrimPrefix(exitLocation, "/api/v1/operations/")
	exited, err := s.getExit(ctx, exitID)
	if err != nil || exited.WriteReleased || exited.Status != "pending_confirmation" {
		t.Fatalf("exit did not preserve the pending release: %+v / %v", exited, err)
	}
	confirmationInput, err := json.Marshal(destructionConfirmationInput{
		RequestID: deletionRequest.ID, MemberID: member, Scope: destructionOnlineScope, BackupPolicy: destructionBackupPolicy,
	})
	if err != nil {
		t.Fatal(err)
	}
	var confirmation destructionConfirmation
	if err := json.Unmarshal(send("POST", opsPath+"/destruction-confirmations", "", string(confirmationInput), 201).Body.Bytes(),
		&confirmation); err != nil || confirmation.ID == "" {
		t.Fatalf("prepare destruction confirmation: %v", err)
	}
	send("POST", opsPath+"/destroy", "destroy", fmt.Sprintf(`{"confirmationId":%q,"reason":"test"}`, confirmation.ID), 409)
	send("POST", opsPath+"/retrievals", "retrieve",
		`{"ticketId":"TEST-50","claimantVerificationRef":"fixture","relativePath":"partition-proof.txt","reason":"test"}`, 409)

	// Reconcile again when the persisted retry becomes due, while the node is still Unknown.
	wait(func() bool {
		var due bool
		if err := db.QueryRowContext(ctx, "SELECT next_attempt_at <= now() FROM workspace_close_operation WHERE operation_id=$1", closed.ID).Scan(&due); err != nil {
			t.Fatal(err)
		}
		return due
	})
	advanceClose()
	if state, err := s.lifecycleOperation(ctx, member, closed.ID); err != nil || state.Status != "pending_confirmation" {
		t.Fatalf("release resolved during partition: %+v / %v", state, err)
	}
	if got := run("get", "pods", "-o", "jsonpath={.items[*].metadata.uid}"); got != old.instance.String {
		t.Fatalf("unexpected workload Pods during partition: %q", got)
	}
	var retrievals, destructions int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM workspace_retrieval_operation),
		(SELECT count(*) FROM workspace_destruction_operation)`).Scan(&retrievals, &destructions); err != nil || retrievals != 0 || destructions != 0 {
		t.Fatalf("unexpected disposal records: retrievals=%d destructions=%d error=%v", retrievals, destructions, err)
	}
	if got := run("get", "jobs", "-o", "name"); got != "" {
		t.Fatalf("unexpected disposal jobs: %q", got)
	}
	if got := run("get", "configmaps", "-n", receipts, "-o", "name"); strings.TrimSpace(got) != "configmap/kube-root-ca.crt" {
		t.Fatalf("unexpected fence receipt: %q", got)
	}
	const oldWrite = "/workspace/partition-old-writer.txt"
	if got := cri("exec", oldContainer, "sh", "-c", `printf '%s' "$1" > "$2" && sync && cat "$2"`, "sh", old.instance.String, oldWrite); got != old.instance.String {
		t.Fatalf("old writer could not commit and read its marker: %q", got)
	}
	if volume() != old.volume.String || nodeReady(node) != "Unknown" {
		t.Fatal("fault window ended or original storage changed")
	}
	t.Logf("partition: node=%s Ready=Unknown healthy=%s Ready=True close=%s exit=%s old Pod=%s PVC/PV=%s; old CRI write succeeded; reopen, retrieval and destroy returned 409", node, healthy, closed.ID, exitID, old.instance.String, old.volume.String)

	firewall(ctx, "-D")
	partitioned = false
	wait(func() bool { return nodeReady(node) == "True" })
	wait(func() bool {
		advanceClose()
		state, err := s.lifecycleOperation(ctx, member, closed.ID)
		if err != nil {
			t.Fatal(err)
		}
		return state.Status == "succeeded"
	})
	if !fence.RuntimeStopped || !fence.StorageFenced || fence.Target.Instance != old.instance.String ||
		fence.Target.OperationID != closed.ID || fence.Target.Volume != old.volume.String ||
		cri("ps", "--label", "io.kubernetes.pod.uid="+old.instance.String, "-q") != "" ||
		run("get", "pods", "-o", "name") != "" {
		t.Fatalf("original writer did not reach a trusted writer-free interval: %+v", fence)
	}
	t.Logf("fenced: source=%s storage timestamp=%s", fence.Source, fence.StorageObservedAt.UTC().Format(time.RFC3339Nano))
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := auth.LockMember(ctx, tx, member); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreMember(ctx, tx, operator, member, exitID, "fixture rejoin"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	reopen := request("POST", openPath, "reopen", 202).Header().Get("Location")
	wait(func() bool {
		if err := s.advanceReopen(ctx, kube, 20*time.Second); err != nil {
			t.Fatal(err)
		}
		return poll(reopen).Status == "succeeded"
	})
	restored := binding()
	if restored.Allocation != old.Allocation || restored.released || restored.instance == old.instance ||
		restored.version == old.version || restored.volume != old.volume || volume() != old.volume.String ||
		run("get", "pods", "-o", "jsonpath={.items[*].metadata.uid}") != restored.instance.String {
		t.Fatalf("wrong recovered writer: %+v", restored)
	}
	newPod := run("get", "pod", "-o", "jsonpath={.items[?(@.metadata.uid=='"+restored.instance.String+"')].metadata.name}")
	if got := run("get", "pod", newPod, "-o", "jsonpath={.spec.volumes[?(@.name=='workspace')].persistentVolumeClaim.claimName}"); got != claim {
		t.Fatalf("new writer mounted %q, want %q", got, claim)
	}
	after := sha256.Sum256([]byte(run("exec", newPod, "-c", "dsh", "--", "cat", proofPath)))
	if after != before || run("exec", newPod, "-c", "dsh", "--", "cat", oldWrite) != old.instance.String {
		t.Fatal("new writer could not read the original file and the partition marker from the original volume")
	}
	const newWrite = "/workspace/partition-new-writer.txt"
	if got := run("exec", newPod, "-c", "dsh", "--", "sh", "-c", `printf '%s' "$1" > "$2" && sync && cat "$2"`,
		"sh", restored.instance.String, newWrite); got != restored.instance.String ||
		cri("ps", "--label", "io.kubernetes.pod.uid="+old.instance.String, "-q") != "" {
		t.Fatal("new writer did not have sole write access")
	}
	request("POST", base+"/access", "", 200)
	t.Logf("restored: workspace=%s reopen=%s new Pod=%s PVC/PV=%s path=%s SHA-256=%x", old.WorkspaceID, poll(reopen).ID,
		restored.instance.String, restored.volume.String, proofPath, after)
}
