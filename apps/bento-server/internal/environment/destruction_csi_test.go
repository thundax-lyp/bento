package environment

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// hostPathReclamationReceipt reads the pinned fixture driver's timestamped logs.
// Require the actual removal log plus the successful DeleteVolume result:
// an idempotent DeleteVolume on an absent volume can also return success.
func hostPathReclamationReceipt(logs, source string, request DestructionObservation) CSIReclamationReceipt {
	if request.Target.Driver != "hostpath.csi.k8s.io" {
		return CSIReclamationReceipt{}
	}
	var removedAt time.Time
	for _, line := range strings.Split(logs, "\n") {
		stamp, body, ok := strings.Cut(line, " ")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if !ok || err != nil || at.Before(request.StartedAt) {
			continue
		}
		if strings.HasSuffix(body, " volume "+request.Target.VolumeHandle+" successfully deleted") {
			removedAt = at
		}
		if removedAt.IsZero() || at.Before(removedAt) {
			continue
		}
		_, payload, ok := strings.Cut(body, "gRPCCall: ")
		var event struct {
			Method  string
			Request struct {
				VolumeID string `json:"volume_id"`
			}
			Error, Response json.RawMessage
		}
		if ok && json.Unmarshal([]byte(payload), &event) == nil && event.Method == "/csi.v1.Controller/DeleteVolume" &&
			event.Request.VolumeID == request.Target.VolumeHandle && string(event.Error) == `""` && string(event.Response) == "{}" {
			_, pvUID, _ := strings.Cut(request.Target.Released.Volume, "/")
			return CSIReclamationReceipt{
				OperationID: request.Target.OperationID, PVUID: pvUID, Driver: request.Target.Driver,
				VolumeHandle: event.Request.VolumeID, Source: source, EventID: bindingDigest([]byte(line)), CompletedAt: at,
			}
		}
	}
	return CSIReclamationReceipt{}
}

func TestHostPathReceiptRequiresActualReclamationAndCurrentOperation(t *testing.T) {
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	completed := started.Add(time.Second)
	request := DestructionObservation{Target: DestructionTarget{
		OperationID: "destroy", Released: StopTarget{Volume: "pvc/pv"},
		VolumeHandle: "volume-1", Driver: "hostpath.csi.k8s.io",
	}, StartedAt: started}
	remove := completed.Format(time.RFC3339Nano) + " controller] volume volume-1 successfully deleted\n"
	report := completed.Format(time.RFC3339Nano) +
		` driver] gRPCCall: {"method":"/csi.v1.Controller/DeleteVolume","request":{"volume_id":"volume-1"},"error":"","response":{}}`
	for name, logs := range map[string]string{
		"idempotent success alone": report,
		"wrong handle":             strings.ReplaceAll(remove+report, "volume-1", "another"),
		"old receipt":              strings.ReplaceAll(remove+report, completed.Format(time.RFC3339Nano), started.Add(-time.Second).Format(time.RFC3339Nano)),
		"failed RPC":               strings.Replace(remove+report, `"error":""`, `"error":"failed"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if got := hostPathReclamationReceipt(logs, "fixture", request); got != (CSIReclamationReceipt{}) {
				t.Fatalf("unexpected receipt: %+v", got)
			}
		})
	}
	got := hostPathReclamationReceipt(remove+report, "fixture", request)
	if !got.confirms(request, completed) {
		t.Fatalf("expected receipt from the original driver: %+v", got)
	}
	for _, mutate := range []func(*CSIReclamationReceipt){
		func(r *CSIReclamationReceipt) { r.OperationID = "wrong" },
		func(r *CSIReclamationReceipt) { r.PVUID = "wrong" },
		func(r *CSIReclamationReceipt) { r.VolumeHandle = "wrong" },
		func(r *CSIReclamationReceipt) { r.Driver = "wrong" },
		func(r *CSIReclamationReceipt) { r.CompletedAt = started.Add(-time.Second) },
	} {
		other := got
		mutate(&other)
		if other.confirms(request, completed) {
			t.Fatalf("accepted a mismatched receipt: %+v", other)
		}
	}
}
