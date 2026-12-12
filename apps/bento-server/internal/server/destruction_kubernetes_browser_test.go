package server

import (
	"context"
	"os"
	"testing"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

// browserDestruction uses distinct Kubernetes credentials for inspection and
// the conditional PVC delete. The fixture observes the pinned CSI backend.
func browserDestruction(t *testing.T, provider environment.Kubernetes) environment.KubernetesDestroyer {
	t.Helper()
	deleter := provider
	deleter.Kubeconfig = os.Getenv("BENTO_A03_DELETER_KUBECONFIG")
	if deleter.Kubeconfig == "" || deleter.Kubeconfig == provider.Kubeconfig {
		t.Fatal("configure a separate K3s identity limited to PVC deletion")
	}
	observer := provider
	observer.Kubeconfig = os.Getenv("BENTO_A03_DESTRUCTION_OBSERVER_KUBECONFIG")
	if observer.Kubeconfig == "" || observer.Kubeconfig == deleter.Kubeconfig || observer.Kubeconfig == provider.Kubeconfig {
		t.Fatal("configure the independent HostPath evidence publisher")
	}
	const namespace = "bento-destruction-evidence"
	probe := provider.ConfigMapDestructionProbe(namespace)
	return environment.KubernetesDestroyer{
		Provider: provider,
		Deleter:  deleter,
		Probe: func(ctx context.Context, request environment.DestructionObservation) (environment.DestructionEvidence, error) {
			if evidence, err := probe(ctx, request); err == nil && evidence.CapacityReceipt != (environment.CapacityRecoveryReceipt{}) {
				return evidence, nil
			}
			if err := observer.PublishHostPathDestructionReceipt(ctx, namespace, request); err != nil {
				return environment.DestructionEvidence{}, err
			}
			return probe(ctx, request)
		},
	}
}
