package environment

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFenceReceiptRejectsMissingStaleAndForeignEvidence(t *testing.T) {
	now := time.Now().UTC()
	target := FenceTarget{
		StopTarget: StopTarget{OperationID: "stop", Instance: "pod", BindingVersion: "sandbox", Volume: "claim/pv"},
		Node:       "node", NodeUID: "node-uid", Driver: hostPathDriver, VolumeHandle: "old-vol",
		RequestedAt: now.Add(-time.Minute),
	}
	valid := FenceEvidence{Target: target, ObservedAt: now, RuntimeStopped: true, StorageFenced: true,
		Source: "test", StorageObservedAt: now}
	for _, tc := range []struct {
		name   string
		change func(*FenceEvidence)
		ok     bool
	}{
		{"confirmed", func(*FenceEvidence) {}, true},
		{"wrong Pod", func(e *FenceEvidence) { e.Target.Instance = "other" }, false},
		{"wrong Sandbox", func(e *FenceEvidence) { e.Target.BindingVersion = "other" }, false},
		{"wrong volume", func(e *FenceEvidence) { e.Target.VolumeHandle = "other" }, false},
		{"stale", func(e *FenceEvidence) { e.ObservedAt = now.Add(-time.Minute) }, false},
		{"missing runtime", func(e *FenceEvidence) { e.RuntimeStopped = false }, false},
		{"old storage event", func(e *FenceEvidence) { e.StorageObservedAt = now.Add(-2 * time.Minute) }, false},
		{"missing source", func(e *FenceEvidence) { e.Source = "" }, false},
		{"missing storage", func(e *FenceEvidence) { e.StorageFenced = false }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := valid
			tc.change(&e)
			raw, _ := json.Marshal(e)
			receipt, _ := json.Marshal(object{"data": object{"evidence": string(raw)}})
			if _, err := readFenceReceipt(receipt, target, now, 30*time.Second); (err == nil) != tc.ok {
				t.Fatalf("unexpected receipt result: %v", err)
			}
		})
	}
	if _, err := readFenceReceipt([]byte(`{"data":{}}`), target, now, 30*time.Second); err == nil {
		t.Fatal("missing ConfigMap data was treated as confirmation")
	}
	if (Kubernetes{}).ConfigMapFenceProbe("") != nil {
		t.Fatal("missing configuration enabled the probe")
	}
}

func TestRuntimeRequiresKnownStoppedState(t *testing.T) {
	for _, tc := range []struct {
		kind, response string
		blocked        bool
	}{
		{"ps", `{"containers":[{"labels":{"io.kubernetes.pod.uid":"old"},"state":"CONTAINER_RUNNING"}]}`, true},
		{"ps", `{"containers":[{"labels":{"io.kubernetes.pod.uid":"old"},"state":"CONTAINER_EXITED"}]}`, false},
		{"ps", `{"containers":[{"labels":{"io.kubernetes.pod.uid":"old"}}]}`, true},
		{"pods", `{"items":[{"metadata":{"uid":"old"},"state":"SANDBOX_READY"}]}`, true},
		{"pods", `{"items":[{"metadata":{"uid":"old"},"state":"SANDBOX_NOTREADY"}]}`, false},
		{"pods", `{}`, true},
		{"pods", `not JSON`, true},
	} {
		if got := runtimeHasWriter([]byte(tc.response), tc.kind, "old"); got != tc.blocked {
			t.Errorf("%s %s: got blocked=%v, want %v", tc.kind, tc.response, got, tc.blocked)
		}
	}
}
