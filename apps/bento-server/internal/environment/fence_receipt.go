package environment

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

func FenceReceiptName(target FenceTarget) string {
	data, _ := json.Marshal(target)
	return "fence-" + bindingDigest(data)[:48]
}

// ConfigMapFenceProbe only reads receipts written by the trusted observer.
// The namespace must allow the Provider to get receipts without editing them.
func (k Kubernetes) ConfigMapFenceProbe(namespace string) FenceProbe {
	if namespace == "" && k.ReplacementNamespace == "" {
		return nil
	}
	return func(ctx context.Context, target FenceTarget) (FenceEvidence, error) {
		if target.Driver == "rbd.csi.ceph.com" && k.ReplacementNamespace != "" && k.ReplacementNamespace != k.Namespace && k.ReplacementNamespace != namespace {
			raw, err := k.run(ctx, nil, "get", "configmap", FenceReceiptName(target), "-n", k.ReplacementNamespace, "-o", "json")
			var cm struct{ Immutable bool }
			if err == nil && json.Unmarshal(raw, &cm) == nil && cm.Immutable {
				e, err := readFenceReceipt(raw, target, time.Now().UTC(), k.Timeouts.Get(config.FenceAge))
				if err == nil && e.hasQuarantine(target) {
					return e, nil
				}
			}
		}
		if namespace == "" {
			return FenceEvidence{}, errors.New("missing runtime evidence namespace")
		}
		bytes, err := k.run(ctx, nil, "get", "configmap", FenceReceiptName(target), "-n", namespace, "-o", "json")
		if err != nil {
			return FenceEvidence{}, err
		}
		e, err := readFenceReceipt(bytes, target, time.Now().UTC(), k.Timeouts.Get(config.FenceAge))
		if !e.RuntimeStopped && err == nil {
			return FenceEvidence{}, errors.New("runtime receipt cannot assert storage-only isolation")
		}
		return e, err
	}
}

func readFenceReceipt(bytes []byte, target FenceTarget, now time.Time, maxAge time.Duration) (FenceEvidence, error) {
	var receipt struct{ Data map[string]string }
	var evidence FenceEvidence
	if json.Unmarshal(bytes, &receipt) != nil ||
		json.Unmarshal([]byte(receipt.Data["evidence"]), &evidence) != nil ||
		!evidence.auditableReceipt(target, now, maxAge) {
		return FenceEvidence{}, errors.New("missing, stale or mismatched fence receipt")
	}
	return evidence, nil
}

func (k Kubernetes) PublishFenceEvidence(ctx context.Context, namespace string, evidence FenceEvidence) error {
	if namespace == "" || !evidence.auditableReceipt(evidence.Target, time.Now().UTC(), k.Timeouts.Get(config.FenceAge)) {
		return errors.New("refusing to write incomplete fence evidence")
	}
	data, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	receipt, err := json.Marshal(object{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": object{"name": FenceReceiptName(evidence.Target), "namespace": namespace},
		"data":     object{"evidence": string(data)},
	})
	if err != nil {
		return err
	}
	_, err = k.run(ctx, receipt, "apply", "--server-side", "--field-manager=bento-fence", "-n", namespace, "-f", "-")
	return err
}

func (e FenceEvidence) auditableReceipt(target FenceTarget, now time.Time, maxAge time.Duration) bool {
	return e.confirms(target, now, maxAge) && e.Source != "" && !e.StorageObservedAt.IsZero() &&
		!e.StorageObservedAt.Before(target.RequestedAt) && !e.StorageObservedAt.After(e.ObservedAt)
}
