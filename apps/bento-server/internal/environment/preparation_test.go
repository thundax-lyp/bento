package environment

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestKubernetesCreatePreparationClassification(t *testing.T) {
	for _, tc := range []struct {
		stderr string
		want   PreparationFailure
	}{
		{"Error from server (Forbidden): error when creating \"STDIN\": private detail", BackendRejected},
		{"Error from server (Invalid): error when creating \"STDIN\": private detail", BackendRejected},
		{"Error from server (AlreadyExists): object already exists", ""},
		{"Error from server (ServiceUnavailable): unavailable", ""},
		{"Unable to connect to the server: unexpected EOF", ""},
	} {
		err := &exec.ExitError{Stderr: []byte(tc.stderr)}
		classified := createFailure(err)
		if got := PreparationStage(classified); got != tc.want {
			t.Fatalf("stage for %q: got %q, want %q", tc.stderr, got, tc.want)
		}
		if tc.want == "" && !errors.Is(classified, err) {
			t.Fatal("unknown result lost original error")
		}
	}
}

func TestKubernetesPreparationEvents(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("requires Node.js for kubectl fixture")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	const kubectl = `#!/usr/bin/env node
const args = process.argv.slice(9);
if (args[0] !== "get" || args[1] !== "events" || args[2] !== "--field-selector" ||
	!/^involvedObject.uid=fixture-uid,type=Warning$/.test(args[3])) process.exit(1);
if (process.env.FIXTURE_EVENT_UNAVAILABLE === "1") process.exit(1);
process.stdout.write(process.env.FIXTURE_EVENT_LIST);
`
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(kubectl), 0700); err != nil {
		t.Fatal(err)
	}
	k := Kubernetes{Kubeconfig: "fixture", Context: "fixture", Namespace: "fixture"}
	var pod fields
	pod.Metadata.UID = "fixture-uid"
	for _, tc := range []struct {
		name, event, phase, node string
		want                     PreparationFailure
	}{
		{"scheduler capacity", `"reason":"FailedScheduling","message":"0/1 nodes are available: 1 Insufficient cpu"`, "Pending", "", InsufficientCapacity},
		{"stale scheduler event", `"reason":"FailedScheduling","message":"1 Insufficient cpu"`, "Pending", "node", ""},
		{"other scheduling constraints", `"reason":"FailedScheduling","message":"node affinity mismatch"`, "Pending", "", ""},
		{"mount failed", `"reason":"FailedMount","message":"private CSI reason"`, "Pending", "node", VolumeMountFailed},
		{"old UID", `"reason":"FailedMount","involvedObject":{"uid":"old"}`, "Pending", "node", ""},
		{"DSH not listening", `"reason":"Unhealthy","message":"Readiness probe failed: private address"`, "Running", "node", DSHStartupFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FIXTURE_EVENT_LIST", `{"items":[{"type":"Warning","involvedObject":{"uid":"fixture-uid"},`+tc.event+`}]}`)
			pod.Spec.NodeName, pod.Status.Phase = tc.node, tc.phase
			if got := k.podPreparation(t.Context(), pod); got != tc.want {
				t.Fatalf("stage = %q, want %q", got, tc.want)
			}
		})
	}
	t.Setenv("FIXTURE_EVENT_LIST", `{"items":[{"type":"Warning","involvedObject":{"uid":"fixture-uid"},
	"reason":"ProvisioningFailed","message":"rpc error: code = ResourceExhausted desc = private storage detail"}]}`)
	if got := k.pendingVolume(t.Context(), "fixture-uid"); got != InsufficientCapacity {
		t.Fatalf("pending PVC stage = %q", got)
	}
	t.Setenv("FIXTURE_EVENT_UNAVAILABLE", "1")
	if got := k.pendingVolume(t.Context(), "fixture-uid"); got != "" {
		t.Fatalf("failed event read inferred stage %q", got)
	}
}
