package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/testfixture"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

func TestNativeDSHReconnectKubernetes(t *testing.T) {
	kubeconfig := os.Getenv("BENTO_BEN0509_KUBECONFIG")
	if kubeconfig == "" {
		t.Skip("requires the dedicated BEN-05-09 stack")
	}
	name := testfixture.Name(t, "ben0509")
	writer := name + "-writer"
	receipts := name + "-evidence"
	const domain = "apps.ben0509.test"
	const portalName = "portal.ben0509.test"
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()

	args := []string{"--kubeconfig", kubeconfig, "--context", "default", "-n", name}
	out, err := exec.CommandContext(ctx, "kubectl", append(args, "get", "nodes", "-o", "jsonpath={.items[*].metadata.name}")...).Output()
	if err != nil || string(out) != name+"-healthy "+writer {
		t.Fatal("expected only the two dedicated BEN-05-09 nodes")
	}
	out, err = exec.CommandContext(ctx, "docker", "exec", writer, "hostname").Output()
	if err != nil || strings.TrimSpace(string(out)) != writer {
		t.Fatal("the dedicated writer hostname must match the Kubernetes node for fence verification")
	}
	module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	if module == "" || os.Getenv("BENTO_AUTH_TEST_DATABASE_URL") == "" {
		t.Fatal("configure the isolated PostgreSQL database and Playwright module")
	}
	db, err := sql.Open("postgres", isolationDatabaseDSN(t, os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")))
	if err != nil {
		t.Fatal("open isolated database")
	}
	defer db.Close()

	provider := environment.Kubernetes{
		Kubeconfig: kubeconfig, Context: "default", Namespace: name, Template: "ben-05-09",
		StorageClass: name + "-rwop", Capacity: "1Gi", Image: name + "-dsh:rc5", Port: 3000, AppDomain: domain,
	}
	probe := provider.ConfigMapFenceProbe(receipts)
	provider.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
		payload, err := json.Marshal(target.StopTarget)
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
			"-e", "BENTO_KUBECONFIG=/tmp/ben0509-kube", "-e", "BENTO_KUBE_CONTEXT=default",
			"-e", "BENTO_KUBE_NAMESPACE="+name, "-e", "BENTO_FENCE_EVIDENCE_NAMESPACE="+receipts,
			writer, "/tmp/ben0509-fence")
		cmd.Stdin = bytes.NewReader(payload)
		if err := cmd.Run(); err != nil {
			return environment.FenceEvidence{}, err
		}
		evidence, err := probe(ctx, target)
		if err == nil {
			t.Logf("fence: operation=%s pod=%s volume=%s source=%s unpublished=%s",
				target.OperationID, target.Instance, target.Volume, evidence.Source, evidence.StorageObservedAt)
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
	host := net.JoinHostPort(portalName, port)
	origin := "https://" + host
	cfg := config.Config{
		Origin: origin, PortalHost: host, Issuer: issuer.URL, ClientID: "bento", ClientSecret: "test",
		Members:   map[auth.Identity]string{{Issuer: issuer.URL, Subject: "admitted"}: "ben0509-member"},
		Retention: time.Hour, Kubernetes: testKubernetesConfig(provider),
	}
	spaces := &workspace.Service{DB: db, Provider: provider, Template: provider.Template}

	// The macOS test runner cannot route to Docker Desktop's Pod network.
	// Bridge only the sandbox connection, keeping the Provider's exact Pod IP.
	original := http.DefaultTransport
	transport := original.(*http.Transport).Clone()
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		ip, port, err := net.SplitHostPort(address)
		if err != nil || port != "3000" || !strings.HasPrefix(ip, "10.42.") || net.ParseIP(ip) == nil {
			return dial(ctx, network, address)
		}
		return dialReconnectPod(writer, ip, port)
	}
	handler, err := func() (http.Handler, error) {
		http.DefaultTransport = transport
		defer func() { http.DefaultTransport = original }()
		return serverHandler(ctx, cfg, spaces)
	}()
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()
	done := make(chan struct{}, 2)
	go func() { spaces.RunCloseOperations(ctx); done <- struct{}{} }()
	go func() { spaces.RunReopenOperations(ctx); done <- struct{}{} }()
	defer func() { cancel(); <-done; <-done }()

	rule := reconnectPartitionRule(t, ctx, args, name, writer)
	encodedRule, err := json.Marshal(rule)
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-05-09-dsh-reconnect.mjs",
		module, origin, portal.Listener.Addr().String(), issuer.URL, kubeconfig)
	cmd.Env = append(os.Environ(), "BENTO_BEN0509_PARTITION_RULE="+string(encodedRule))
	result, err := cmd.CombinedOutput()
	t.Logf("%s", result)
	if err != nil {
		t.Fatal(err)
	}
	var stops int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM workspace_close_operation").Scan(&stops); err != nil || stops != 2 {
		t.Fatalf("expected exactly two explicit close operations, got %d: %v", stops, err)
	}
}

func reconnectPartitionRule(t *testing.T, ctx context.Context, kubeArgs []string, network, writer string) []string {
	t.Helper()
	networkIP := func(container string) string {
		format := "{{with index .NetworkSettings.Networks \"" + network + "\"}}{{.IPAddress}}{{end}}"
		out, err := exec.CommandContext(ctx, "docker", "inspect", "-f", format, container).Output()
		if err != nil {
			t.Fatalf("inspect dedicated container %s: %v", container, err)
		}
		return strings.TrimSpace(string(out))
	}
	apiIP := networkIP(network + "-api")
	nodeArgs := append(kubeArgs, "get", "node", writer, "-o", "jsonpath={.status.addresses[?(@.type=='InternalIP')].address}")
	out, err := exec.CommandContext(ctx, "kubectl", nodeArgs...).Output()
	if err != nil || net.ParseIP(apiIP).To4() == nil || networkIP(writer) != string(out) {
		t.Fatal("control plane and writer must belong to the dedicated Docker network")
	}

	tag := "ben0509-" + rand.Text()
	rule := []string{"OUTPUT", "-d", apiIP, "-p", "tcp", "--dport", "6443", "-m", "comment", "--comment", tag, "-j", "DROP"}
	// CommandContext can kill Node before its finally block. Only the parent
	// owns this tagged rule's fallback cleanup, using a fresh deadline.
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		list := func() ([]byte, error) {
			return exec.CommandContext(cleanupCtx, "docker", "exec", writer, "iptables", "-w", "-S", "OUTPUT").Output()
		}
		out, err := list()
		if err != nil {
			t.Errorf("inspect partition rule after browser exit: %v", err)
			return
		}
		if !bytes.Contains(out, []byte(tag)) {
			return
		}
		remove := append([]string{"exec", writer, "iptables", "-w", "-D"}, rule...)
		if err := exec.CommandContext(cleanupCtx, "docker", remove...).Run(); err != nil {
			t.Errorf("remove partition rule after browser exit: %v", err)
			return
		}
		out, err = list()
		if err != nil || bytes.Contains(out, []byte(tag)) {
			t.Errorf("partition rule removal was not confirmed: %v", err)
			return
		}
		t.Log("parent removed and verified its partition rule after browser exit")
	})
	return rule
}

func dialReconnectPod(node, ip, port string) (net.Conn, error) {
	return dialReconnectCommand(exec.Command("docker", "exec", "-i", node, "/tmp/ben0509-relay/ld-linux-aarch64.so.1", "--library-path", "/tmp/ben0509-relay", "/tmp/ben0509-relay/busybox", "nc", ip, port))
}

func dialReconnectCommand(cmd *exec.Cmd) (net.Conn, error) {
	client, bridge := net.Pipe()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		client.Close()
		bridge.Close()
		return nil, err
	}
	cmd.Stdout = bridge
	if err := cmd.Start(); err != nil {
		stdin.Close()
		client.Close()
		bridge.Close()
		return nil, err
	}
	go func() {
		_, _ = io.Copy(stdin, bridge)
		_ = stdin.Close()
		_ = cmd.Process.Kill()
	}()
	go func() {
		_ = cmd.Wait()
		_ = bridge.Close()
	}()
	return client, nil
}
