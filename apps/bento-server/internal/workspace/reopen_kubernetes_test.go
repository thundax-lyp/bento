package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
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

func TestReopenOriginalVolumeKubernetesHTTP(t *testing.T) {
	config, restricted := os.Getenv("BENTO_REOPEN_TEST_KUBECONFIG"), os.Getenv("BENTO_REOPEN_TEST_RESTRICTED_KUBECONFIG")
	if config == "" || restricted == "" {
		t.Skip("requires the BEN-05-02 isolated K3s cluster and volume-read denial profile")
	}
	node := os.Getenv("BENTO_REOPEN_TEST_NODE")
	if node == "" {
		node = testfixture.Name(t, "ben0502")
	}
	namespace, receipts := node, node+"-evidence"
	const member = "reopen-member"
	const summaryPath = "/api/v1/workspaces/default"
	const openPath = summaryPath + "/open"
	const proofPath = "/workspace/reopen-proof.txt"

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	kube := environment.Kubernetes{Kubeconfig: config, Context: "default", Namespace: namespace,
		Template: "reopen-fixture", Image: node + "-fixture:1", StorageClass: namespace + "-rwop",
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
	if run("get", "nodes", "-o", "jsonpath={.items[*].metadata.name}") != node {
		t.Fatal("requires the dedicated BEN-05-02 node")
	}
	wait := func(check func() bool) {
		t.Helper()
		for !check() {
			select {
			case <-ctx.Done():
				t.Fatal("timed out awaiting isolated reopen")
			case <-time.After(time.Second):
			}
		}
	}

	probe := kube.ConfigMapFenceProbe(receipts)
	kube.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
		raw, err := json.Marshal(target.StopTarget)
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
			"-e", "BENTO_KUBECONFIG=/etc/rancher/k3s/k3s.yaml", "-e", "BENTO_KUBE_CONTEXT=default",
			"-e", "BENTO_KUBE_NAMESPACE="+namespace, "-e", "BENTO_FENCE_EVIDENCE_NAMESPACE="+receipts,
			node, "/tmp/"+node+"-fence")
		cmd.Stdin = bytes.NewReader(raw)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("fence observer: %v: %s", err, out)
			return environment.FenceEvidence{}, err
		}
		return probe(ctx, target)
	}

	db := workspaceTestDB(t)
	for _, schema := range []string{Schema, gateway.Schema} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	s := Service{DB: db, Provider: kube, Template: kube.Template}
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
		return auth.Session{MemberID: member}, nil
	})
	mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", proxy.Access)
	request := func(method, path, key string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, "https://portal.example"+path, nil)
		r.Header.Set("Origin", "https://portal.example")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d %s, want %d", method, path, w.Code, w.Body, status)
		}
		return w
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

	closeLocation := request("POST", base+"/release", "release", 202).Header().Get("Location")
	wait(func() bool {
		if err := s.advanceClose(ctx, kube, 20*time.Second); err != nil {
			t.Fatal(err)
		}
		return poll(closeLocation).Status == "succeeded"
	})
	released := poll(closeLocation)
	location := request("POST", openPath, "reopen", 202).Header().Get("Location")
	reserved := poll(location)
	var saved environment.ReopenTarget
	advance := func(provider reopenFunc) {
		t.Helper()
		attempted := false
		wait(func() bool {
			err := s.advanceReopen(ctx, reopenFunc(func(ctx context.Context, target environment.ReopenTarget) (environment.Observation, error) {
				attempted = true
				if target.OperationID != reserved.ID || target.Generation == "" || target.Released.OperationID != released.ID ||
					target.Released.Allocation != old.Allocation || target.Released.Volume != old.volume.String ||
					target.Released.Instance != old.instance.String || target.Released.BindingVersion != old.version.String {
					t.Fatalf("wrong reservation target: %+v", target)
				}
				if saved.OperationID != "" && saved != target {
					t.Fatal("reopen retry changed the reservation")
				}
				saved = target
				return provider(ctx, target)
			}), 20*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			return attempted
		})
	}
	replay := func(status string) {
		t.Helper()
		if got := request("POST", openPath, "reopen", 202).Header().Get("Location"); got != location {
			t.Fatalf("same-key replay changed operation: %q", got)
		}
		if op := poll(location); op.ID != reserved.ID || op.Kind != "open" || op.Status != status {
			t.Fatalf("unexpected reopen operation: %+v", op)
		}
	}
	unavailable := func() {
		t.Helper()
		replay("pending_confirmation")
		request("POST", openPath, "competing-reopen", 409)
		state, r := current(), binding()
		if state.WorkspaceID != old.WorkspaceID || state.EnvironmentState != "provisioning" ||
			state.OpenOperationID != reserved.ID || state.PreparationPhase != "checking_reopen" || state.AppURL != "" ||
			!r.released || r.instance != old.instance || r.version != old.version || r.volume != old.volume {
			t.Fatalf("pending reopen published a binding: %+v / %+v", state, r)
		}
		request("POST", base+"/access", "", 404)
		if got := strings.TrimSpace(run("get", "pod,pvc", "-o", "name")); got != "persistentvolumeclaim/"+claim {
			t.Fatalf("pending reopen changed the Pod/PVC inventory: %q", got)
		}
		if got := strings.TrimSpace(run("get", "pv", "-o", "name")); got != "persistentvolume/"+pv || volume() != old.volume.String {
			t.Fatalf("pending reopen changed the PV inventory or original UIDs: %q", got)
		}
	}
	blocked := kube
	blocked.Kubeconfig = restricted
	advance(func(ctx context.Context, target environment.ReopenTarget) (environment.Observation, error) {
		result, err := blocked.Reopen(ctx, target)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || !bytes.Contains(exit.Stderr, []byte("Forbidden")) || !bytes.Contains(exit.Stderr, []byte(claim)) {
			t.Fatalf("expected the original claim read to be denied, got %+v / %v", result, err)
		}
		return result, err
	})
	unavailable()
	t.Logf("volume read denied: workspace=%s release=%s reopen=%s generation=%s old-writer=%s old-binding=%s PVC/PV=%s",
		old.WorkspaceID, saved.Released.OperationID, saved.OperationID, saved.Generation, old.instance.String, old.version.String, old.volume.String)

	for _, volumes := range [][2]string{{"wrong-volume", "wrong-volume"}, {old.volume.String, "wrong-mount"}} {
		advance(func(_ context.Context, target environment.ReopenTarget) (environment.Observation, error) {
			return environment.Observation{
				Allocation: target.Released.Allocation, Volume: volumes[0], MountedVolume: volumes[1], DSHReady: true,
				Binding: environment.Binding{Instance: "wrong-writer", Version: "wrong-version", Target: "http://fixture",
					AppURL: "https://fixture.apps.example", LaunchToken: "fixture-token"},
			}, nil
		})
		unavailable()
		t.Logf("Server rejected observation: original=%s reported=%s mounted=%s", old.volume.String, volumes[0], volumes[1])
	}

	for poll(location).Status != "succeeded" {
		advance(kube.Reopen)
	}
	replay("succeeded")
	state, restored := current(), binding()
	if state.WorkspaceID != old.WorkspaceID || state.EnvironmentState != "ready" || state.AppURL == "" ||
		restored.Allocation != old.Allocation || restored.released || restored.instance == old.instance ||
		restored.version == old.version || restored.volume != old.volume || volume() != old.volume.String {
		t.Fatalf("wrong recovered binding: %+v / %+v", state, restored)
	}
	newPod := run("get", "pod", "-o", "jsonpath={.items[?(@.metadata.uid=='"+restored.instance.String+"')].metadata.name}")
	if mounted := run("get", "pod", newPod, "-o", "jsonpath={.spec.volumes[?(@.name=='workspace')].persistentVolumeClaim.claimName}"); mounted != claim {
		t.Fatalf("reopened Pod mounted %q, want %q", mounted, claim)
	}
	after := sha256.Sum256([]byte(run("exec", newPod, "-c", "dsh", "--", "cat", proofPath)))
	if before != after {
		t.Fatalf("file bytes changed at %s: %x -> %x", proofPath, before, after)
	}
	request("POST", base+"/access", "", 200)
	t.Logf("restored: workspace=%s reopen=%s writer=%s binding=%s PVC/PV=%s path=%s SHA-256=%x",
		old.WorkspaceID, reserved.ID, restored.instance.String, restored.version.String, restored.volume.String, proofPath, after)
}
