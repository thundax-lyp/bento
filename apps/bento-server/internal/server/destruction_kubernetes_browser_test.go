package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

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
	return environment.KubernetesDestroyer{
		Provider: provider,
		Deleter:  deleter,
		Probe: func(ctx context.Context, request environment.DestructionObservation) (environment.DestructionEvidence, error) {
			handle := request.Target.VolumeHandle
			if request.Target.Driver != "hostpath.csi.k8s.io" || strings.Contains(handle, "/") ||
				handle == "" || handle == "." || handle == ".." {
				return environment.DestructionEvidence{}, errors.New("expected an isolated HostPath CSI volume")
			}
			receipt, err := provider.ObserveHostPathReclamation(ctx, request)
			if err != nil {
				return environment.DestructionEvidence{}, err
			}
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", provider.Kubeconfig, "--context", provider.Context,
				"-n", "default", "exec", "csi-hostpathplugin-0", "-c", "hostpath", "--", "sh", "-ec",
				`test -d /csi-data-dir && test ! -e "/csi-data-dir/$1"`, "sh", handle)
			if data, err := cmd.CombinedOutput(); err != nil {
				return environment.DestructionEvidence{}, fmt.Errorf("original backend path still present or unavailable: %w (%s)", err, data)
			}
			return environment.DestructionEvidence{
				Target: request.Target, ObservedAt: time.Now().UTC(), OnlineDeleted: true, StorageReceipt: receipt,
			}, nil
		},
	}
}
