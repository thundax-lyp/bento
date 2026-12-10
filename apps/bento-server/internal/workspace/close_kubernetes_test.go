package workspace

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
)

func TestCloseUnknownKubernetesHTTP(t *testing.T) {
	config := os.Getenv("BENTO_CLOSE_TEST_KUBECONFIG")
	if config == "" {
		t.Skip("requires the disposable BEN-04-02 K3s cluster")
	}
	const node = "bento-ben0402-k3s"
	const namespace = "bento-ben0402"
	const receipts = namespace + "-evidence"

	for _, kind := range []string{"stop", "release"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			kube := environment.Kubernetes{Kubeconfig: config, Context: "default", Namespace: namespace,
				Template: "close-test", Image: "bento-ben0402-fixture:1", StorageClass: "bento-ben0402-rwop",
				Capacity: "1Gi", AppDomain: "apps.example", Port: 3080}
			run := func(args ...string) string {
				t.Helper()
				cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", config, "-n", namespace}, args...)...)
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("Kubernetes observation %s failed: %v", args[0], err)
				}
				return string(out)
			}
			if run("get", "nodes", "-o", "jsonpath={.items[*].metadata.name}") != node {
				t.Fatal("the dedicated BEN-04-02 node is required")
			}
			wait := func(check func() bool) {
				t.Helper()
				for !check() {
					select {
					case <-ctx.Done():
						t.Fatal("timed out awaiting isolated lifecycle observation")
					case <-time.After(time.Second):
					}
				}
			}
			db := workspaceTestDB(t)
			sqlExec := func(query string, args ...any) {
				t.Helper()
				if _, err := db.ExecContext(ctx, query, args...); err != nil {
					t.Fatal(err)
				}
			}
			sqlExec(Schema)
			sqlExec(gateway.Schema)
			space := kind + "-" + strings.ToLower(rand.Text())
			allocation := environment.Allocation{WorkspaceID: space, MemberID: kind, Key: space, Template: kube.Template}
			var original environment.Observation
			wait(func() bool {
				_ = kube.Ensure(ctx, allocation)
				original, _ = kube.Inspect(ctx, allocation)
				return original.Confirms(allocation)
			})
			pod := run("get", "pods", "-o", "jsonpath={.items[?(@.metadata.uid=='"+original.Instance+"')].metadata.name}")
			claim := run("get", "pod", pod, "-o", "jsonpath={.spec.volumes[?(@.name=='workspace')].persistentVolumeClaim.claimName}")
			writers := func() []string {
				t.Helper()
				var pods struct {
					Items []struct {
						Metadata struct{ UID string }
						Spec     struct {
							Volumes []struct {
								PersistentVolumeClaim struct {
									ClaimName string
									ReadOnly  bool
								}
							}
						}
					}
				}
				if err := json.Unmarshal([]byte(run("get", "pods", "-o", "json")), &pods); err != nil {
					t.Fatal(err)
				}
				var ids []string
				for _, item := range pods.Items {
					for _, volume := range item.Spec.Volumes {
						if volume.PersistentVolumeClaim.ClaimName == claim && !volume.PersistentVolumeClaim.ReadOnly {
							ids = append(ids, item.Metadata.UID)
						}
					}
				}
				return ids
			}
			if claim == "" {
				t.Fatal("original Pod has no Workspace claim")
			}
			run("exec", pod, "--", "sh", "-c", "printf 'original-%s' \"$1\" > /workspace/proof", "sh", kind)
			sum := sha256.Sum256([]byte("original-" + kind))
			sqlExec(`INSERT INTO default_workspace (member_id,workspace_id,operation_id,allocation_key,template,instance,version,volume,target)
 VALUES ($1,$2,'initial-open',$3,$4,$5,$6,$7,$8)`, kind, space, space, kube.Template,
				original.Instance, original.Version, original.Volume, original.Target)
			connected, disconnected := make(chan struct{}), make(chan struct{})
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/active" {
					close(connected)
					<-r.Context().Done()
					close(disconnected)
					return
				}
				http.SetCookie(w, &http.Cookie{Name: "dsh-auth-fixture", Value: "local"})
				w.Header().Set("Location", "./")
				w.WriteHeader(http.StatusSeeOther)
			}))
			defer func() {
				cancel()
				backend.Close()
			}()
			s := Service{DB: db, Provider: kube, Template: kube.Template}
			identity := gateway.Identity{MemberID: kind, SessionID: "fixture-session"}
			proxy := &gateway.Gateway{
				PortalOrigin: "https://portal.example", Store: gateway.PostgresStore{DB: db},
				Identity: func(*http.Request) (gateway.Identity, bool) { return identity, true },
				Active:   func(context.Context, gateway.Identity) bool { return true },
				Ready: func(ctx context.Context, member, workspace string) (gateway.Binding, bool) {
					b, ok := s.Ready(ctx, member, workspace)
					return gateway.Binding{Host: space + ".apps.example", BackendURL: backend.URL,
						InstanceID: b.Instance, Version: b.Version, LaunchToken: b.LaunchToken}, ok
				},
			}
			s.CloseWorkspace = proxy.CloseWorkspace
			mux := http.NewServeMux()
			s.Register(mux, func(*http.Request) (auth.Session, error) {
				return auth.Session{MemberID: kind}, nil
			})
			mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", proxy.Access)
			send := func(handler http.Handler, method, address, key string, cookie *http.Cookie) *httptest.ResponseRecorder {
				r := httptest.NewRequestWithContext(ctx, method, address, nil)
				r.Header.Set("Origin", "https://"+r.Host)
				r.Header.Set("Idempotency-Key", key)
				if cookie != nil {
					r.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				return w
			}
			portal := func(method, path, key string, status int) *httptest.ResponseRecorder {
				t.Helper()
				res := send(mux, method, "https://portal.example"+path, key, nil)
				if res.Code != status {
					t.Fatalf("%s %s: expected %d, got %d", method, path, status, res.Code)
				}
				return res
			}
			base := "/api/v1/workspaces/" + space
			ticket := func() string {
				t.Helper()
				res := portal("POST", base+"/access", "", http.StatusOK)
				var body struct{ EntryURL string }
				if json.Unmarshal(res.Body.Bytes(), &body) != nil || body.EntryURL == "" {
					t.Fatal("missing entry URL")
				}
				return body.EntryURL
			}
			entry := send(proxy, "GET", ticket(), "", nil)
			var cookie *http.Cookie
			for _, candidate := range entry.Result().Cookies() {
				if candidate.Name == "__Host-bento-env" {
					cookie = candidate
				}
			}
			if entry.Code != http.StatusSeeOther || cookie == nil {
				t.Fatalf("entry exchange failed with status %d", entry.Code)
			}
			unused := ticket()
			app := "https://" + space + ".apps.example"
			stream := make(chan struct{})
			go func() {
				defer close(stream)
				send(proxy, "GET", app+"/active", "", cookie)
			}()
			await := func(event <-chan struct{}) {
				t.Helper()
				select {
				case <-event:
				case <-time.After(10 * time.Second):
					cancel() // Ensure the fixture backend does not block teardown.
					t.Fatal("timed out awaiting proxied connection state")
				}
			}
			await(connected)
			closePath := base + "/" + kind
			location := portal("POST", closePath, "close-key", http.StatusAccepted).Header().Get("Location")
			id := strings.TrimPrefix(location, "/api/v1/operations/")
			if id == "" || id == location {
				t.Fatal("missing persisted close operation")
			}
			await(disconnected)
			await(stream)
			if send(proxy, "GET", unused, "", nil).Code != http.StatusNotFound ||
				send(proxy, "GET", app+"/", "", cookie).Code != http.StatusUnauthorized {
				t.Fatal("old Gateway grants still worked after close acceptance")
			}
			portal("POST", base+"/access", "", http.StatusNotFound)

			advance := func(provider environment.StopProvider) {
				t.Helper()
				sqlExec("UPDATE workspace_close_operation SET next_attempt_at = now() WHERE operation_id = $1", id)
				if err := s.advanceClose(ctx, provider, 20*time.Second); err != nil {
					t.Fatal(err)
				}
			}
			readOp := func(path string) operation {
				t.Helper()
				var op operation
				if json.Unmarshal(portal("GET", path, "", http.StatusOK).Body.Bytes(), &op) != nil {
					t.Fatal("invalid operation response")
				}
				return op
			}
			pending := func() {
				t.Helper()
				res := portal("GET", "/api/v1/workspaces/default", "", http.StatusOK)
				var got summary
				if json.Unmarshal(res.Body.Bytes(), &got) != nil || got.EnvironmentState != "closing" ||
					got.CloseKind != kind || got.CloseOperationID != id || got.AppURL != "" {
					t.Fatal("summary did not expose the original pending close")
				}
				if op := readOp(location); op.Status != "pending_confirmation" || op.ID != id || op.Kind != kind {
					t.Fatalf("unexpected pending operation: %+v", op)
				}
				if replay := portal("POST", closePath, "close-key", http.StatusAccepted).Header().Get("Location"); replay != location {
					t.Fatal("close replay changed operation")
				}
				portal("POST", "/api/v1/workspaces/default/open", "early-reopen", http.StatusConflict)
				portal("POST", base+"/access", "", http.StatusNotFound)
			}
			probe := kube.ConfigMapFenceProbe(receipts)
			var hideReceipt, receiptObserved bool
			kube.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
				raw, err := json.Marshal(target.StopTarget)
				if err != nil {
					return environment.FenceEvidence{}, err
				}
				cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
					"-e", "BENTO_KUBECONFIG=/etc/rancher/k3s/k3s.yaml", "-e", "BENTO_KUBE_CONTEXT=default",
					"-e", "BENTO_KUBE_NAMESPACE="+namespace, "-e", "BENTO_FENCE_EVIDENCE_NAMESPACE="+receipts,
					node, "/tmp/bento-ben0402-fence")
				cmd.Stdin = bytes.NewReader(raw)
				if err := cmd.Run(); err != nil {
					return environment.FenceEvidence{}, err
				}
				evidence, err := probe(ctx, target)
				receiptObserved = err == nil && evidence.RuntimeStopped && evidence.StorageFenced
				if hideReceipt {
					return environment.FenceEvidence{}, errors.New("trusted receipt unavailable at Provider")
				}
				return evidence, err
			}
			if kind == "release" {
				assertCloseAPIUnavailable(t, kube, advance)
				pending()
				if ids := writers(); len(ids) != 1 || ids[0] != original.Instance {
					t.Fatalf("unavailable backend changed the original writer: %v", ids)
				}
				run("exec", pod, "--", "sh", "-c", "touch /workspace/old-writer-still-running")
				t.Logf("operation=%s original live writer=%s volume=%s; Gateway disconnected and no new writer", id, original.Instance, original.Volume)
			} else {
				hideReceipt = true
				wait(func() bool {
					advance(kube)
					return receiptObserved
				})
				pending()
				if ids := writers(); len(ids) != 0 {
					t.Fatalf("writers remained with the trusted receipt withheld: %v", ids)
				}
				t.Logf("operation=%s stopped writer=%s volume=%s; CRI/CSI receipt withheld, Gateway disconnected, zero writers", id, original.Instance, original.Volume)
				hideReceipt = false
			}
			wait(func() bool {
				advance(kube)
				return readOp(location).Status == "succeeded"
			})
			if !receiptObserved || len(writers()) != 0 {
				t.Fatal("trusted completion did not establish a writer-free interval")
			}
			reopen := portal("POST", "/api/v1/workspaces/default/open", "reopen", http.StatusAccepted).Header().Get("Location")
			wait(func() bool {
				if err := s.advanceReopen(ctx, kube, 20*time.Second); err != nil {
					t.Fatal(err)
				}
				return readOp(reopen).Status == "succeeded"
			})
			rebound, err := s.load(ctx, kind)
			if ids := writers(); err != nil || rebound.volume.String != original.Volume ||
				rebound.instance.String == original.Instance || len(ids) != 1 || ids[0] != rebound.instance.String ||
				sha256.Sum256([]byte(run("exec", pod, "--", "cat", "/workspace/proof"))) != sum {
				t.Fatal("reopen did not expose one new writer with the original volume and bytes")
			}
			portal("POST", base+"/access", "", http.StatusOK)
			t.Logf("close=%s reopen=%s new writer=%s original volume=%s sha256=%x", id, readOp(reopen).ID, rebound.instance.String, rebound.volume.String, sum)
		})
	}
}

func assertCloseAPIUnavailable(t *testing.T, kube environment.Kubernetes, advance func(environment.StopProvider)) {
	t.Helper()
	var calls atomic.Int32
	outage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer outage.Close()
	kube.Kubeconfig = filepath.Join(t.TempDir(), "outage.json")
	config := `{"apiVersion":"v1","kind":"Config","clusters":[{"name":"fixture","cluster":{"server":"` + outage.URL +
		`"}}],"contexts":[{"name":"default","context":{"cluster":"fixture","user":"fixture"}}],"users":[{"name":"fixture","user":{}}]}`
	if err := os.WriteFile(kube.Kubeconfig, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	advance(kube)
	if calls.Load() == 0 {
		t.Fatal("the Kubernetes client did not encounter the unavailable backend")
	}
}
