package environment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestKubernetesCrossClusterLifecycle(t *testing.T) {
	config := os.Getenv("BENTO_PROVIDER_E2E_KUBECONFIG")
	if config == "" {
		t.Skip("requires an isolated platform Pod and sandbox cluster")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	k := Kubernetes{
		Kubeconfig: config, Context: os.Getenv("BENTO_PROVIDER_E2E_CONTEXT"), Namespace: "bento-sandbox",
		Template: "isolated-lifecycle", Image: os.Getenv("BENTO_PROVIDER_E2E_IMAGE"),
		StorageClass: os.Getenv("BENTO_PROVIDER_E2E_STORAGE"), Capacity: "1Gi", AppDomain: "apps.example", Port: 3080,
	}
	if k.Context == "" || k.Image == "" || k.StorageClass == "" {
		t.Fatal("missing isolated provider test configuration")
	}
	if _, err := k.run(ctx, nil, "get", "namespace", k.Namespace); err == nil {
		t.Fatal("Provider unexpectedly has cluster namespace access")
	}
	if _, err := k.run(ctx, nil, "get", "secrets"); err == nil {
		t.Fatal("Provider unexpectedly has Secret list access")
	}

	id := fmt.Sprint(time.Now().UnixNano())
	allocation := Allocation{WorkspaceID: id, MemberID: "isolated-test", Key: id, Template: k.Template}
	_, sandboxName, _ := names(allocation)
	wait := func(description string, step func() (bool, error)) {
		t.Helper()
		for {
			ok, err := step()
			if ok {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("%s: %v (last result: %v)", description, ctx.Err(), err)
			case <-time.After(time.Second):
			}
		}
	}

	var original Observation
	wait("allocate and inspect original sandbox", func() (bool, error) {
		if err := k.Ensure(ctx, allocation); err != nil {
			return false, err
		}
		var err error
		original, err = k.Inspect(ctx, allocation)
		return original.Confirms(allocation), err
	})
	assertPrivateTarget(t, ctx, original.Target)
	payload := []byte("Bento isolated cross-cluster proof for Workspace " + allocation.WorkspaceID)
	if _, err := k.run(ctx, payload, "exec", "-i", sandboxName, "-c", "dsh", "--",
		"sh", "-c", "cat > /workspace/cross-cluster-proof.txt"); err != nil {
		t.Fatal(err)
	}

	stop := StopTarget{allocation, "cross-cluster-stop", original.Instance, original.Version, original.Volume}
	wait("suspend through the sandbox API", func() (bool, error) {
		if _, err := k.Stop(ctx, stop); err != nil {
			return false, err
		}
		f, err := k.get(ctx, sandboxResource, sandboxName)
		return err == nil && f.suspended(), err
	})
	k.ProbeFence = k.ConfigMapFenceProbe("bento-fence")
	if state, err := k.Stop(ctx, stop); state != StopPending || err == nil {
		t.Fatalf("missing receipt did not leave stop pending: %s, %v", state, err)
	}
	reservation := ReopenTarget{Released: stop, OperationID: "cross-cluster-reopen", Generation: "2"}
	if _, err := k.Reopen(ctx, reservation); err == nil {
		t.Fatal("reopen accepted an unconfirmed previous writer")
	}
	t.Log("verified missing evidence keeps stop and reopen blocked")

	request, err := json.Marshal(stop)
	if err != nil {
		t.Fatal(err)
	}
	// The isolated node operator receives this target, never credentials.
	fmt.Printf("BENTO_PROVIDER_STOP_TARGET %s\n", request)
	wait("read trusted receipt through the sandbox API", func() (bool, error) {
		state, err := k.Stop(ctx, stop)
		return state == StopReleased && err == nil, err
	})

	var reopened Observation
	wait("reopen using the original volume", func() (bool, error) {
		var err error
		reopened, err = k.Reopen(ctx, reservation)
		return reopened.Confirms(allocation), err
	})
	if reopened.Instance == original.Instance || reopened.Version == original.Version || reopened.Volume != original.Volume {
		t.Fatal("reopen failed to rotate the writer while retaining the original volume")
	}
	retry, err := k.Reopen(ctx, reservation)
	if err != nil || retry.Instance != reopened.Instance || retry.Version != reopened.Version {
		t.Fatalf("reopen retry changed the binding: %v", err)
	}
	assertPrivateTarget(t, ctx, reopened.Target)
	readback, err := k.run(ctx, nil, "exec", sandboxName, "-c", "dsh", "--", "cat", "/workspace/cross-cluster-proof.txt")
	if err != nil || sha256.Sum256(readback) != sha256.Sum256(payload) {
		t.Fatalf("original file read-back failed: %v", err)
	}
	t.Logf("cross-cluster release confirmed; same PVC/PV; new writer; original file SHA-256 %x", sha256.Sum256(readback))
}

func assertPrivateTarget(t *testing.T, ctx context.Context, address string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil || resp.StatusCode != http.StatusOK || !bytes.Equal(body, []byte("kubernetes test application")) {
		t.Fatalf("private Pod target did not return the fixture: status %d, error %v", resp.StatusCode, err)
	}
}
