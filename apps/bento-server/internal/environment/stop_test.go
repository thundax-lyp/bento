package environment

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFenceRequiresBothFreshMatchingObservations(t *testing.T) {
	now := time.Now().UTC()
	target := FenceTarget{
		StopTarget: StopTarget{OperationID: "stop", Instance: "pod", BindingVersion: "sandbox", Volume: "pvc/pv"},
		Node:       "node", NodeUID: "node-uid", Driver: "driver", VolumeHandle: "volume",
		RequestedAt: now.Add(-time.Minute),
	}
	for _, tc := range []struct {
		name   string
		change func(*FenceEvidence)
		ok     bool
	}{
		{"matching", func(*FenceEvidence) {}, true},
		{"runtime unknown", func(e *FenceEvidence) { e.RuntimeStopped = false }, false},
		{"storage unknown", func(e *FenceEvidence) { e.StorageFenced = false }, false},
		{"stale", func(e *FenceEvidence) { e.ObservedAt = now.Add(-45 * time.Second) }, false},
		{"before stop", func(e *FenceEvidence) { e.ObservedAt = target.RequestedAt.Add(-time.Second) }, false},
		{"future", func(e *FenceEvidence) { e.ObservedAt = now.Add(time.Second) }, false},
		{"different writer", func(e *FenceEvidence) { e.Target.Instance = "replacement" }, false},
		{"different volume", func(e *FenceEvidence) { e.Target.VolumeHandle = "replacement" }, false},
		{"different node", func(e *FenceEvidence) { e.Target.NodeUID = "replacement" }, false},
		{"different operation", func(e *FenceEvidence) { e.Target.OperationID = "replacement" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := FenceEvidence{Target: target, ObservedAt: now, RuntimeStopped: true, StorageFenced: true}
			tc.change(&e)
			if e.confirms(target, now, 30*time.Second) != tc.ok {
				t.Fatalf("confirmation did not match expected %v", tc.ok)
			}
		})
	}
}

func TestSuspensionRequiresControllerConfirmationForCurrentGeneration(t *testing.T) {
	for _, tc := range []struct {
		name, spec, status string
		ok                 bool
	}{
		{"current", "Suspended", `"status":"True","reason":"PodTerminated","observedGeneration":2`, true},
		{"stale", "Suspended", `"status":"True","reason":"PodTerminated","observedGeneration":1`, false},
		{"terminating", "Suspended", `"status":"False","reason":"PodTerminating","observedGeneration":2`, false},
		{"resumed", "Running", `"status":"True","reason":"PodTerminated","observedGeneration":2`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sandbox fields
			err := json.Unmarshal([]byte(`{"metadata":{"generation":2},"spec":{"operatingMode":"`+
				tc.spec+`"},"status":{"conditions":[{"type":"Suspended",`+tc.status+`}]}}`), &sandbox)
			if err != nil || sandbox.suspended() != tc.ok {
				t.Fatalf("unexpected suspension confirmation, parse error %v", err)
			}
		})
	}
}
