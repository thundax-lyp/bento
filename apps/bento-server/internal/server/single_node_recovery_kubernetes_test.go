package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

const recoveryControl = "ben0604-control"
const recoveryWriter = "ben0604-writer"
const recoveryStorage = "ben0604-storage"
const recoveryNamespace = "bento-sandbox"
const recoveryReceipts = "bento-fence"

func TestNativeDSHSingleNodeRecovery(t *testing.T) {
	kubeconfig := os.Getenv("BENTO_BEN0604_KUBECONFIG")
	if kubeconfig == "" {
		t.Skip("requires a dedicated BEN-06-04 Lima cluster")
	}
	if os.Getenv("LIMA_HOME") == "" {
		t.Fatal("configure the dedicated Lima home")
	}
	fault := os.Getenv("BENTO_BEN0604_FAULT")
	if fault != "sandbox" && fault != "storage" {
		t.Fatal("select sandbox or storage fault")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	kube := recoveryKube{kubeconfig}
	nodes, err := kube.run(ctx, "get", "nodes", "-o", "jsonpath={.items[*].metadata.name}")
	if err != nil || nodes != "ben0604-control ben0604-standby ben0604-storage ben0604-writer" {
		t.Fatal("expected only the four dedicated BEN-06-04 nodes")
	}
	cluster, err := kube.run(ctx, "get", "ns", "kube-system", "-o", "jsonpath={.metadata.uid}")
	controlCluster, controlErr := recoveryCommand(ctx, "limactl", "shell", recoveryControl, "--", "sudo", "kubectl",
		"get", "ns", "kube-system", "-o", "jsonpath={.metadata.uid}")
	if err != nil || controlErr != nil || cluster == "" || cluster != controlCluster {
		t.Fatal("kubeconfig does not address the dedicated Lima control plane")
	}
	module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if module == "" || dsn == "" {
		t.Fatal("configure the isolated database and Playwright")
	}
	db, err := sql.Open("postgres", isolationDatabaseDSN(t, dsn))
	if err != nil {
		t.Fatal("open isolated database")
	}
	defer db.Close()

	const domain = "apps.ben0604.test"
	provider := environment.Kubernetes{
		Kubeconfig: kubeconfig, Context: "default", Namespace: recoveryNamespace, Template: "ben-06-04",
		StorageClass: "ben0604-longhorn", AccessMode: "ReadWriteOncePod", Capacity: "1Gi",
		Image: "bento-local-dsh:9f684b3", RuntimeClass: "ben0604-dsh", Port: 3000, AppDomain: domain,
		PDFMaxBytes: 262144, PDFWorkspaceQuotaBytes: 1048576,
	}
	probe := provider.ConfigMapFenceProbe(recoveryReceipts)
	provider.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
		evidence, err := kube.observeFence(ctx, fault, target)
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		if err := provider.PublishFenceEvidence(ctx, recoveryReceipts, evidence); err != nil {
			return environment.FenceEvidence{}, err
		}
		evidence, err = probe(ctx, target)
		if err == nil {
			t.Logf("fence: operation=%s oldPod=%s volume=%s source=%s at=%s",
				target.OperationID, target.Instance, target.VolumeHandle, evidence.Source, evidence.ObservedAt.Format(time.RFC3339Nano))
		}
		return evidence, err
	}

	issuer := admissionIssuer(t)
	defer issuer.Close()
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	_, port, err := net.SplitHostPort(portal.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	host := net.JoinHostPort("portal.ben0604.test", port)
	origin := "https://" + host
	cfg := config.Config{
		Origin: origin, PortalHost: host, Issuer: issuer.URL, ClientID: "bento", ClientSecret: "test",
		Members:   map[auth.Identity]string{{Issuer: issuer.URL, Subject: "admitted"}: "ben0604-member"},
		Retention: time.Hour, Kubernetes: testKubernetesConfig(provider),
	}
	spaces := &workspace.Service{DB: db, Provider: provider, Template: provider.Template}
	transport := sandboxTransport(cfg.Timeouts)
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		ip, port, err := net.SplitHostPort(address)
		if err != nil || port != "3000" || !strings.HasPrefix(ip, "10.42.") || net.ParseIP(ip) == nil {
			return dial(ctx, network, address)
		}
		return dialReconnectCommand(exec.Command("limactl", "shell", recoveryControl, "--", "nc", ip, port))
	}
	handler, err := serverHandlerWithSandboxTransport(ctx, cfg, spaces, transport)
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()
	done := make(chan struct{}, 2)
	go func() { spaces.RunCloseOperations(ctx); done <- struct{}{} }()
	go func() { spaces.RunReopenOperations(ctx); done <- struct{}{} }()
	defer func() { cancel(); <-done; <-done }()

	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-06-04-single-node-recovery.mjs",
		module, origin, issuer.URL, kubeconfig, fault, cluster)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}

	var confirmedAt time.Time
	var oldPod, newPod, oldVersion, newVersion, volume, reopenID, generation string
	err = db.QueryRowContext(ctx, `
SELECT c.write_release_confirmed_at, c.instance, w.instance, c.binding_version,
       w.version, w.volume, r.operation_id, r.generation
FROM workspace_close_operation c
JOIN workspace_reopen_operation r ON r.close_operation_id = c.operation_id
JOIN default_workspace w ON w.workspace_id = c.workspace_id
WHERE c.status = 'succeeded' AND r.status = 'succeeded'
  AND NOT w.closing AND NOT w.released AND w.volume = c.volume`).Scan(
		&confirmedAt, &oldPod, &newPod, &oldVersion, &newVersion, &volume, &reopenID, &generation)
	if err != nil || oldPod == newPod || oldVersion == newVersion || confirmedAt.IsZero() {
		t.Fatalf("missing durable writer handover: %v", err)
	}
	t.Logf("handover: released_at=%s old_pod=%s new_pod=%s volume=%s reopen=%s generation=%s",
		confirmedAt.UTC().Format(time.RFC3339Nano), oldPod, newPod, volume, reopenID, generation)
}

type recoveryKube struct{ config string }

func (k recoveryKube) run(ctx context.Context, args ...string) (string, error) {
	return recoveryCommand(ctx, "kubectl", append([]string{"--kubeconfig", k.config, "--context", "default"}, args...)...)
}

func recoveryCommand(ctx context.Context, binary string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, binary, args...).Output()
	return strings.TrimSpace(string(out)), err
}

func (k recoveryKube) observeFence(ctx context.Context, fault string, target environment.FenceTarget) (environment.FenceEvidence, error) {
	empty := environment.FenceEvidence{}
	if target.Driver != "driver.longhorn.io" || target.Node != recoveryWriter {
		return empty, errors.New("unexpected original driver or writer")
	}
	nodeUID, err := k.run(ctx, "get", "node", recoveryWriter, "-o", "jsonpath={.metadata.uid}")
	if err != nil || nodeUID != target.NodeUID {
		return empty, errors.New("original writer node identity changed")
	}
	source := "lima-cri/longhorn-v1"
	if fault == "sandbox" {
		status, err := recoveryCommand(ctx, "limactl", "list", recoveryWriter, "--format", "{{.Status}}")
		if err != nil || status != "Stopped" {
			return empty, errors.New("original VM power-off is unconfirmed")
		}
		source = "lima-poweroff/longhorn-v1"
	} else {
		running, err := recoveryCommand(ctx, "limactl", "shell", recoveryWriter, "--", "sudo", "k3s", "crictl",
			"ps", "-q", "--label", "io.kubernetes.pod.uid="+target.Instance)
		if err != nil || running != "" {
			return empty, errors.New("original CRI container stop is unconfirmed")
		}
	}
	_, pvUID, ok := strings.Cut(target.Volume, "/")
	if !ok || pvUID == "" {
		return empty, errors.New("missing bound PV UID")
	}
	pv, err := k.run(ctx, "get", "pv", target.VolumeHandle, "-o", "jsonpath={.metadata.uid}{\"/\"}{.spec.csi.volumeHandle}")
	if err != nil || pv != pvUID+"/"+target.VolumeHandle {
		return empty, errors.New("original Longhorn PV identity changed")
	}
	raw, err := k.run(ctx, "-n", "longhorn-system", "get", "volumes.longhorn.io", target.VolumeHandle, "-o", "json")
	var volume struct {
		Spec   struct{ NodeID string }
		Status struct{ CurrentNodeID, State string }
	}
	if err != nil || json.Unmarshal([]byte(raw), &volume) != nil ||
		volume.Spec.NodeID != "" || volume.Status.CurrentNodeID != "" || volume.Status.State != "detached" {
		return empty, errors.New("Longhorn has not detached the original volume")
	}
	attachments, err := k.run(ctx, "get", "volumeattachments.storage.k8s.io", "-o",
		fmt.Sprintf("jsonpath={.items[?(@.spec.source.persistentVolumeName==%q)].metadata.name}", target.VolumeHandle))
	if err != nil || attachments != "" {
		return empty, errors.New("original Kubernetes VolumeAttachment remains")
	}
	if fault == "storage" {
		mount := "/var/lib/kubelet/pods/" + target.Instance + "/volumes/kubernetes.io~csi/" + target.VolumeHandle + "/mount"
		state, err := recoveryCommand(ctx, "limactl", "shell", recoveryWriter, "--", "sudo", "sh", "-ec",
			"if mountpoint -q -- \"$1\"; then echo mounted; else test ! -e \"$1\" && echo removed; fi", "sh", mount)
		if err != nil || state != "removed" {
			return empty, errors.New("original CSI mount removal is unconfirmed")
		}
	}
	now := time.Now().UTC()
	return environment.FenceEvidence{Target: target, RuntimeStopped: true, StorageFenced: true,
		Source: source, ObservedAt: now, StorageObservedAt: now}, nil
}
