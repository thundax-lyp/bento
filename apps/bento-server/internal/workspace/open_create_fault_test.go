package workspace

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/gateway"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/testfixture"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/web"
)

type createFaults struct {
	hide                   atomic.Bool
	pvcPosts, sandboxPosts atomic.Int32
	createdSandbox         atomic.Pointer[string]
}

func createFaultProxy(t *testing.T, config, namespace string) (string, *createFaults) {
	t.Helper()
	data, err := exec.CommandContext(t.Context(), "kubectl", "--kubeconfig", config,
		"--context", "default", "config", "view", "--minify", "--flatten", "--raw", "-o", "json").Output()
	var upstream struct {
		Clusters []struct {
			Cluster struct {
				Server string
				CA     string `json:"certificate-authority-data"`
			}
		}
		Users []struct {
			User struct {
				Cert string `json:"client-certificate-data"`
				Key  string `json:"client-key-data"`
			}
		}
	}
	if err != nil || json.Unmarshal(data, &upstream) != nil || len(upstream.Clusters) != 1 || len(upstream.Users) != 1 {
		t.Fatal("could not read isolated cluster configuration")
	}
	decode := func(encoded string) []byte {
		t.Helper()
		b, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal("invalid isolated cluster certificate data")
		}
		return b
	}
	cluster, user := upstream.Clusters[0].Cluster, upstream.Users[0].User
	target, err := url.Parse(cluster.Server)
	if err != nil || target.Scheme != "https" {
		t.Fatal("expected isolated HTTPS Kubernetes API")
	}
	roots := x509.NewCertPool()
	cert, err := tls.X509KeyPair(decode(user.Cert), decode(user.Key))
	if err != nil || !roots.AppendCertsFromPEM(decode(cluster.CA)) {
		t.Fatal("could not configure isolated Kubernetes TLS")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}}}
	t.Cleanup(transport.CloseIdleConnections)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = transport
	pvcPath := "/api/v1/namespaces/" + namespace + "/persistentvolumeclaims"
	sandboxPath := "/apis/agents.x-k8s.io/v1beta1/namespaces/" + namespace + "/sandboxes"
	faults := &createFaults{}
	dropped := errors.New("drop the committed Kubernetes create response")
	proxy.ModifyResponse = func(r *http.Response) error {
		if r.Request.Method != http.MethodPost || r.Request.URL.Path != sandboxPath {
			return nil
		}
		if r.StatusCode != http.StatusCreated {
			t.Errorf("Sandbox POST returned %d", r.StatusCode)
			return nil
		}
		var created openKubeObject
		if err := json.NewDecoder(r.Body).Decode(&created); err != nil || created.Metadata.UID == "" {
			t.Error("could not verify the committed Sandbox UID")
		}
		faults.createdSandbox.Store(&created.Metadata.UID)
		faults.hide.Store(true)
		return dropped
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		if errors.Is(err, dropped) {
			panic(http.ErrAbortHandler)
		}
		t.Errorf("isolated Kubernetes upstream %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "isolated Kubernetes upstream unavailable", http.StatusBadGateway)
	}
	clientToken := rand.Text()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+clientToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet && faults.hide.Load() &&
			(strings.HasPrefix(r.URL.Path, pvcPath+"/") || strings.HasPrefix(r.URL.Path, sandboxPath+"/")) {
			http.Error(w, "isolated Kubernetes observation unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == pvcPath && faults.pvcPosts.Add(1) == 1 {
			faults.hide.Store(true)
			panic(http.ErrAbortHandler)
		}
		if r.Method == http.MethodPost && r.URL.Path == sandboxPath {
			faults.sandboxPosts.Add(1)
		}
		r.Header.Del("Authorization")
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	path := filepath.Join(t.TempDir(), "fault-kubeconfig")
	conf := fmt.Sprintf(`{"apiVersion":"v1","kind":"Config","current-context":"default",
"clusters":[{"name":"fault","cluster":{"server":%q,"certificate-authority-data":%q}}],
"contexts":[{"name":"default","context":{"cluster":"fault","user":"fixture"}}],
"users":[{"name":"fixture","user":{"token":%q}}]}`, server.URL, ca, clientToken)
	if err := os.WriteFile(path, []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	return path, faults
}

func TestDefaultOpenKubernetesCreateUnknown(t *testing.T) {
	config := os.Getenv("BENTO_CREATE_TEST_KUBECONFIG")
	if config == "" {
		t.Skip("requires an isolated BEN-02-03 K3s cluster")
	}
	image := os.Getenv("BENTO_CREATE_TEST_IMAGE")
	if !strings.HasPrefix(image, testfixture.Name(t, "ben0203")+"-") || os.Getenv("BENTO_WORKSPACE_TEST_DATABASE_URL") == "" {
		t.Fatal("explicit test image and dedicated PostgreSQL required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	namespace := "bento-create-test-" + strings.ToLower(rand.Text())
	run := func(ctx context.Context, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", config,
			"--context", "default", "-n", namespace, "--request-timeout=15s"}, args...)...)
		data, err := cmd.Output()
		if err != nil {
			t.Fatalf("kubectl %s: %v", args[0], err)
		}
		return data
	}
	if strings.TrimSpace(string(run(ctx, "get", "nodes", "-o", "name"))) != "node/"+testfixture.Name(t, "ben0203") {
		t.Fatal("explicit BEN-02-03 single-node cluster required")
	}
	run(ctx, "create", "namespace", namespace)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		run(ctx, "delete", "namespace", namespace, "--timeout=60s")
	})
	faultConfig, faults := createFaultProxy(t, config, namespace)
	if _, err := exec.CommandContext(ctx, "kubectl", "--kubeconfig", faultConfig, "--context", "default",
		"get", "--raw", "/version").Output(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			t.Fatalf("Kubernetes fault proxy preflight failed: %s", e.Stderr)
		}
		t.Fatal(err)
	}
	db, _ := workspaceTestConnection(t)
	if _, err := db.ExecContext(ctx, Schema+gateway.Schema); err != nil {
		t.Fatal(err)
	}
	provider := environment.Kubernetes{Kubeconfig: faultConfig, Context: "default", Namespace: namespace,
		Template: "open-test", Image: image, StorageClass: "bento-open-rwop", Capacity: "1Gi", AppDomain: "example.test", Port: 3080}
	service := Service{DB: db, Provider: provider, Template: provider.Template}
	const login = "ben0203-session"
	if _, err := db.ExecContext(ctx, `INSERT INTO bento_login_sessions (session_id, member_id, expires_at)
 VALUES ($1, 'alice', now() + interval '1 hour')`, fmt.Sprintf("%x", sha256.Sum256([]byte(login)))); err != nil {
		t.Fatal(err)
	}
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": base, "authorization_endpoint": base + "/authorize",
			"token_endpoint": base + "/token", "jwks_uri": base + "/jwks",
		})
	}))
	defer issuer.Close()
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	origin := "https://" + server.Listener.Addr().String()
	identity, err := auth.New(ctx, issuer.URL, "bento", "test", origin, nil, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	web.RegisterPortal(mux, identity, nil, nil)
	service.ExitSession = identity.FromRequest
	service.Register(mux, identity.ReadSession)
	gate := &gateway.Gateway{
		PortalOrigin: origin, Store: gateway.PostgresStore{DB: db},
		Identity: func(r *http.Request) (gateway.Identity, bool) {
			session, ok := identity.FromRequest(r)
			return gateway.Identity{MemberID: session.MemberID, SessionID: session.SessionID}, ok
		},
		Active: func(ctx context.Context, user gateway.Identity) bool {
			session, ok := identity.LookupSession(ctx, user.SessionID)
			return ok && gateway.Identity(session) == user
		},
		Ready: func(ctx context.Context, member, id string) (gateway.Binding, bool) {
			b, ok := service.Ready(ctx, member, id)
			return gateway.Binding{Host: id + ".example.test", InstanceID: b.Instance,
				Version: b.Version, BackendURL: b.Target, LaunchToken: b.LaunchToken}, ok
		},
	}
	mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", gate.Access)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.Host, ".example.test") {
			gate.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	server.StartTLS()
	call := func(method, path string, status int, result any) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: login})
		req.Header.Set("Origin", server.URL)
		req.Header.Set("Idempotency-Key", "original-click")
		r, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		if r.StatusCode != status {
			t.Fatalf("%s %s returned %d, want %d", method, path, r.StatusCode, status)
		}
		if result != nil {
			if err := json.NewDecoder(r.Body).Decode(result); err != nil {
				t.Fatal(err)
			}
		}
	}
	load := func() record {
		t.Helper()
		r, err := service.load(ctx, "alice")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	list := func(kind string) []openKubeObject {
		t.Helper()
		var result struct{ Items []openKubeObject }
		if err := json.Unmarshal(run(ctx, "get", kind, "-o", "json"), &result); err != nil {
			t.Fatal(err)
		}
		return result.Items
	}

	call("GET", "/", 200, nil)
	var accepted operation
	call("POST", openTestPath+"/open", 202, &accepted)
	original := load()
	location := openTestOperations + accepted.ID
	pending := func() {
		t.Helper()
		var op operation
		call("GET", location, 200, &op)
		if op.ID != original.operationID || op.Status != "pending_confirmation" || load() != original {
			t.Fatal("unknown result changed the original reservation")
		}
		var state summary
		call("GET", openTestPath, 200, &state)
		if state.OpenOperationID != op.ID || state.WorkspaceID != original.WorkspaceID || state.AppURL != "" {
			t.Fatal("portal cannot resume the original operation safely")
		}
		call("POST", "/api/v1/workspaces/"+original.WorkspaceID+"/access", 404, nil)
	}
	if accepted.ID == "" || accepted.Status != "pending_confirmation" || original.instance.Valid {
		t.Fatal("expected a persisted, pending platform receipt")
	}
	pending()
	if posts, claims, sandboxes := faults.pvcPosts.Load(), len(list("pvc")), len(list("sandboxes")); posts != 1 || claims != 0 || sandboxes != 0 {
		t.Fatalf("after dropped request: PVC POSTs=%d PVCs=%d Sandboxes=%d", posts, claims, sandboxes)
	}
	t.Logf("operation %s: PVC request dropped before delivery; read outage kept the reservation and zero resources", accepted.ID)
	faults.hide.Store(false)
	poll := func(done func() bool) {
		t.Helper()
		for !done() {
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
				t.Fatal("timed out waiting on the original Kubernetes allocation")
			}
		}
	}
	poll(func() bool {
		pending()
		return faults.createdSandbox.Load() != nil
	})
	pending()
	claims, sandboxes := list("pvc"), list("sandboxes")
	if len(claims) != 1 || len(sandboxes) != 1 || sandboxes[0].Metadata.UID != *faults.createdSandbox.Load() ||
		faults.pvcPosts.Load() != 2 || faults.sandboxPosts.Load() != 1 {
		t.Fatal("lost Sandbox receipt failed to preserve the committed object and single create")
	}
	claim, sandbox := claims[0], sandboxes[0]
	t.Logf("operation %s: Sandbox %s committed, receipt dropped; read outage kept the binding unconfirmed", accepted.ID, sandbox.Metadata.UID)
	faults.hide.Store(false)
	run(ctx, "label", "sandbox", sandbox.Metadata.Name, "bento-pv=foreign", "--overwrite")
	pending()
	if faults.sandboxPosts.Load() != 1 {
		t.Fatal("mismatch triggered another create")
	}
	run(ctx, "label", "sandbox", sandbox.Metadata.Name, "bento-pv="+sandbox.Metadata.Labels["bento-pv"], "--overwrite")

	poll(func() bool {
		var current operation
		call("GET", location, 200, &current)
		if current.ID != accepted.ID {
			t.Fatal("restored operation changed identity")
		}
		return current.Status == "succeeded"
	})
	ready := load()
	var replay operation
	call("POST", openTestPath+"/open", 202, &replay)
	if replay.ID != accepted.ID || replay.Status != "succeeded" || load() != ready || ready.Allocation != original.Allocation {
		t.Fatal("successful replay changed the reservation or binding")
	}
	pods := list("pods")
	if len(pods) != 1 || len(list("pvc")) != 1 || len(list("sandboxes")) != 1 ||
		faults.pvcPosts.Load() != 2 || faults.sandboxPosts.Load() != 1 {
		t.Fatal("unexpected second resource or write endpoint")
	}
	pod := pods[0]
	var volume openKubeObject
	if err := json.Unmarshal(run(ctx, "get", "pv", claim.Spec.VolumeName, "-o", "json"), &volume); err != nil {
		t.Fatal(err)
	}
	owner := sha256.Sum256([]byte(strings.Join([]string{ready.MemberID, ready.WorkspaceID, ready.Key, ready.Template}, "\x00")))
	if ready.volume.String != claim.Metadata.UID+"/"+volume.Metadata.UID || ready.version.String != sandbox.Metadata.UID ||
		ready.instance.String != pod.Metadata.UID || volume.Spec.ClaimRef.UID != claim.Metadata.UID ||
		volume.Spec.ClaimRef.Namespace != namespace || volume.Spec.ClaimRef.Name != claim.Metadata.Name ||
		claim.Metadata.Labels["bento-owner"] != fmt.Sprintf("%x", owner[:28]) ||
		sandbox.Metadata.Labels["bento-owner"] != claim.Metadata.Labels["bento-owner"] ||
		len(pod.Metadata.OwnerReferences) != 1 || !pod.Metadata.OwnerReferences[0].Controller ||
		pod.Metadata.OwnerReferences[0].UID != sandbox.Metadata.UID ||
		len(claim.Spec.AccessModes) != 1 || claim.Spec.AccessModes[0] != "ReadWriteOncePod" {
		t.Fatal("Kubernetes and the database disagree on the original writer")
	}
	var entry struct{ EntryURL string }
	call("POST", "/api/v1/workspaces/"+ready.WorkspaceID+"/access", 200, &entry)
	entryURL, err := url.Parse(entry.EntryURL)
	if err != nil || entryURL.Scheme != "https" || entryURL.Host != ready.WorkspaceID+".example.test" ||
		entryURL.Path != "/_bento/entry" || entryURL.Query().Get("ticket") == "" {
		t.Fatal("gateway did not grant access to the original Workspace")
	}
	forward := exec.CommandContext(ctx, "kubectl", "--kubeconfig", config, "--context", "default",
		"-n", namespace, "port-forward", "--address=127.0.0.1", "pod/"+pod.Metadata.Name, ":3080")
	stdout, err := forward.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := forward.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = forward.Process.Kill()
		_ = forward.Wait()
	}()
	lines := bufio.NewScanner(stdout)
	if !lines.Scan() {
		t.Fatal("original Pod could not open a loopback port forward")
	}
	address, found := strings.CutPrefix(lines.Text(), "Forwarding from ")
	address, _, separated := strings.Cut(address, " -> ")
	if !found || !separated || !strings.HasPrefix(address, "127.0.0.1:") {
		t.Fatal("unexpected port-forward endpoint")
	}
	go func() {
		for lines.Scan() {
		}
	}()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", address)
	}}
	defer transport.CloseIdleConnections()
	gate.Transport = transport
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	visit := func(path string, cookies ...*http.Cookie) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "GET", server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = entryURL.Host
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	exchanged := visit(entryURL.RequestURI())
	_ = exchanged.Body.Close()
	if exchanged.StatusCode != 303 || exchanged.Header.Get("Location") != "/" {
		t.Fatalf("Gateway entry exchange returned %d", exchanged.StatusCode)
	}
	app := visit("/", exchanged.Cookies()...)
	defer app.Body.Close()
	content, err := io.ReadAll(app.Body)
	if err != nil || app.StatusCode != 200 || string(content) != "BEN-02-03 fixture" {
		t.Fatal("the Gateway did not open the recovered original application")
	}

	var events struct{ Items []struct{ Reason string } }
	if err := json.Unmarshal(run(ctx, "get", "events", "--field-selector", "involvedObject.uid="+claim.Metadata.UID, "-o", "json"), &events); err != nil {
		t.Fatal(err)
	}
	provisioned := false
	for _, event := range events.Items {
		provisioned = provisioned || event.Reason == "ProvisioningSucceeded"
	}
	if !provisioned {
		t.Fatal("missing CSI provisioning event for the original PVC")
	}
	run(ctx, "exec", pod.Metadata.Name, "-c", "dsh", "--", "sh", "-ec", "printf proof > /workspace/ben0203-proof")
	if string(run(ctx, "exec", pod.Metadata.Name, "-c", "dsh", "--", "cat", "/workspace/ben0203-proof")) != "proof" {
		t.Fatal("the recovered writer cannot read its original mounted volume")
	}
	var rows, keys int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM default_workspace),
 (SELECT count(*) FROM workspace_initial_open_key)`).Scan(&rows, &keys); err != nil || rows != 1 || keys != 1 {
		t.Fatalf("unexpected reservations after recovery: workspace=%d keys=%d (%v)", rows, keys, err)
	}
	t.Logf("operation %s: recovered PVC %s, PV %s, Sandbox %s, Pod %s",
		accepted.ID, claim.Metadata.UID, volume.Metadata.UID, sandbox.Metadata.UID, pod.Metadata.UID)
}
