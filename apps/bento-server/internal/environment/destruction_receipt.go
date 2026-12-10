package environment

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// DestructionReceiptName binds the trusted report to one submission window.
func DestructionReceiptName(request DestructionObservation) string {
	data, _ := json.Marshal(request)
	return "destroy-" + bindingDigest(data)[:48]
}

type destructionReceipt struct {
	Observation    DestructionObservation
	ObservedAt     time.Time
	Source         string
	OnlineDeleted  bool
	StorageReceipt CSIReclamationReceipt
}

// ConfigMapDestructionProbe reads a trusted storage observer's receipt.
// The Provider and PVC deleter must both lack write access to those receipts.
func (k Kubernetes) ConfigMapDestructionProbe(namespace string) DestructionProbe {
	return func(ctx context.Context, request DestructionObservation) (DestructionEvidence, error) {
		data, err := k.run(ctx, nil, "get", "configmap", DestructionReceiptName(request), "-n", namespace, "-o", "json")
		if err != nil {
			return DestructionEvidence{}, err
		}
		return readDestructionReceipt(data, request, time.Now())
	}
}

func readDestructionReceipt(data []byte, request DestructionObservation, now time.Time) (DestructionEvidence, error) {
	var config struct{ Data map[string]string }
	var receipt destructionReceipt
	if json.Unmarshal(data, &config) != nil || json.Unmarshal([]byte(config.Data["evidence"]), &receipt) != nil ||
		receipt.Observation.Target != request.Target || !receipt.Observation.StartedAt.Equal(request.StartedAt) ||
		receipt.Source == "" || receipt.ObservedAt.Before(request.StartedAt) || receipt.ObservedAt.After(now) {
		return DestructionEvidence{}, errors.New("missing or mismatched destruction receipt")
	}
	if receipt.StorageReceipt != (CSIReclamationReceipt{}) && !receipt.StorageReceipt.confirms(request, receipt.ObservedAt) {
		return DestructionEvidence{}, errors.New("invalid CSI reclamation receipt")
	}
	return DestructionEvidence{Target: request.Target, ObservedAt: now,
		OnlineDeleted: receipt.OnlineDeleted, StorageReceipt: receipt.StorageReceipt}, nil
}
