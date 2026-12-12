package environment

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDestructionReceiptUsesOriginalTargetAndWindow(t *testing.T) {
	now := time.Now().UTC()
	request := DestructionObservation{Target: DestructionTarget{
		OperationID: "original", Driver: "hostpath.csi.k8s.io", VolumeHandle: "handle", Released: StopTarget{Volume: "claim/pv"},
	}, StartedAt: now.Add(-time.Minute)}
	receipt := destructionReceipt{Observation: request, ObservedAt: now.Add(-time.Second),
		Source: "storage-observer", OnlineDeleted: true}
	read := func(receipt destructionReceipt) (DestructionEvidence, error) {
		t.Helper()
		body, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(object{"data": object{"evidence": string(body)}})
		if err != nil {
			t.Fatal(err)
		}
		return readDestructionReceipt(data, request, now)
	}
	valid, err := read(receipt)
	if err != nil || !valid.OnlineDeleted || valid.ObservedAt != now || valid.StorageReceipt != (CSIReclamationReceipt{}) {
		t.Fatalf("valid online-only evidence lost: %+v %v", valid, err)
	}
	receipt.StorageReceipt = CSIReclamationReceipt{
		OperationID: "original", PVUID: "pv", Driver: request.Target.Driver,
		VolumeHandle: "handle", Source: "fixture", EventID: "event", CompletedAt: receipt.ObservedAt.Add(-time.Second),
	}
	receipt.CapacityReceipt = CapacityRecoveryReceipt{
		Basis: HostPathAllocationReleased, CSIEventID: "event", ObservedAt: receipt.ObservedAt,
	}
	if valid, err := read(receipt); err != nil || valid.CapacityReceipt != receipt.CapacityReceipt {
		t.Fatalf("lost valid capacity evidence: %+v %v", valid, err)
	}
	for _, alter := range []func(*destructionReceipt){
		func(r *destructionReceipt) { r.Observation.Target.OperationID = "different" },
		func(r *destructionReceipt) { r.Observation.Target.VolumeHandle = "different" },
		func(r *destructionReceipt) { r.Observation.StartedAt = now },
		func(r *destructionReceipt) { r.ObservedAt = request.StartedAt.Add(-time.Second) },
		func(r *destructionReceipt) { r.ObservedAt = now.Add(time.Second) },
		func(r *destructionReceipt) { r.Source = "" },
		func(r *destructionReceipt) { r.OnlineDeleted = false },
		func(r *destructionReceipt) { r.StorageReceipt = CSIReclamationReceipt{} },
		func(r *destructionReceipt) { r.CapacityReceipt.Basis = "unsupported" },
		func(r *destructionReceipt) { r.CapacityReceipt.CSIEventID = "replacement" },
		func(r *destructionReceipt) { r.CapacityReceipt.ObservedAt = request.StartedAt },
		func(r *destructionReceipt) { r.CapacityReceipt.ObservedAt = now },
		func(r *destructionReceipt) {
			r.StorageReceipt = CSIReclamationReceipt{OperationID: "original", PVUID: "different",
				Driver: "driver", VolumeHandle: "handle", Source: "CSI", EventID: "123", CompletedAt: r.ObservedAt}
		},
	} {
		invalid := receipt
		alter(&invalid)
		if evidence, err := read(invalid); err == nil || evidence.OnlineDeleted {
			t.Fatalf("invalid receipt advanced deletion: %+v", invalid)
		}
	}
}
