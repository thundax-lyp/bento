package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

// TestWorkspaceExitKubernetesBrowser uses the production portal, Gateway and
// Provider with a signed test issuer and an independently configured cluster.
func TestWorkspaceExitKubernetesBrowser(t *testing.T) {
	path := os.Getenv("BENTO_A03_BROWSER_CONFIG")
	if path == "" {
		t.Skip("set BENTO_A03_BROWSER_CONFIG for the disposable BEN-A03 stack")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var browserConfig map[string]any
	if err := json.Unmarshal(data, &browserConfig); err != nil {
		t.Fatal(err)
	}
	evidence := os.Getenv("BENTO_A03_EVIDENCE")
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	provider := environment.Kubernetes{
		Kubeconfig: os.Getenv("BENTO_KUBECONFIG"), Context: os.Getenv("BENTO_KUBE_CONTEXT"),
		Namespace: "bento-sandbox", Template: "ben-a03", StorageClass: os.Getenv("BENTO_STORAGE_CLASS"),
		Image: os.Getenv("BENTO_DSH_IMAGE"), Port: 3000, Capacity: "1Gi", AppDomain: "apps.bento-a03.test",
	}
	if evidence == "" || dsn == "" || provider.Kubeconfig == "" || provider.Context == "" ||
		provider.StorageClass == "" || provider.Image == "" {
		t.Fatal("configure isolated database, Provider kubeconfig, StorageClass, DSH image and new evidence path")
	}
	provider.ProbeFence = provider.ConfigMapFenceProbe("bento-fence")

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	issuer, _ := unstartedAdmissionIssuer(t, nil)
	if port := os.Getenv("BENTO_A03_ISSUER_PORT"); port != "" {
		// An existing sample is bound to its original loopback issuer URL.
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
		if err != nil {
			t.Fatal(err)
		}
		if err := issuer.Listener.Close(); err != nil {
			_ = listener.Close()
			t.Fatal(err)
		}
		issuer.Listener = listener
	}
	issuer.Start()
	defer issuer.Close()
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	host := net.JoinHostPort("portal.bento-a03.test", port)
	members := map[auth.Identity]string{}
	subjects := map[string]string{}
	for _, account := range []string{"alice", "bob", "operator"} {
		subjects[account] = account
		members[auth.Identity{Issuer: issuer.URL, Subject: account}] = "ben-a03-" + account
	}
	operations, _ := browserConfig["operationsExit"].(map[string]any)
	retention := time.Hour
	if retrieval, ok := operations["retrieval"].(map[string]any); ok && retrieval["verifyExpiry"] == true {
		retention = 180 * time.Second
	}
	cfg := config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: issuer.URL, ClientID: "bento", ClientSecret: "test",
		Members: members, Operators: map[string]bool{"ben-a03-operator": true}, Retention: retention, Kubernetes: testKubernetesConfig(provider),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	spaces := &workspace.Service{DB: db, Provider: provider, Template: provider.Template}
	if operations["destruction"] == true {
		spaces.Destroyer = browserDestruction(t, provider)
	}
	if operations["retrieval"] != nil {
		kubeconfig := os.Getenv("BENTO_RETRIEVAL_KUBECONFIG")
		kubeContext := os.Getenv("BENTO_RETRIEVAL_KUBE_CONTEXT")
		image := os.Getenv("BENTO_RETRIEVAL_IMAGE")
		if kubeconfig == "" || kubeconfig == provider.Kubeconfig || kubeContext == "" || image == "" {
			t.Fatal("configure a separate retrieval kubeconfig, context and reader image")
		}
		retriever := &environment.KubernetesRetrier{
			Provider: provider, Image: image,
			Runner: environment.Kubernetes{Kubeconfig: kubeconfig, Context: kubeContext, Namespace: provider.Namespace},
		}
		if err := retriever.VerifyRunnerIdentity(ctx); err != nil {
			t.Fatal(err)
		}
		spaces.Retrier = retriever
	}
	server.Config.Handler, err = serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	startDestruction := make(chan struct{})
	if spaces.Destroyer != nil && spaces.Retrier != nil {
		// Keep the operation locked while the browser exercises the denial paths.
		// This route exists only on the isolated httptest server.
		const releasePath = "/__ben-a03/start-destruction"
		var startOnce sync.Once
		mux := http.NewServeMux()
		mux.Handle("/", server.Config.Handler)
		mux.HandleFunc("POST "+releasePath, func(w http.ResponseWriter, _ *http.Request) {
			startOnce.Do(func() { close(startDestruction) })
			w.WriteHeader(http.StatusNoContent)
		})
		server.Config.Handler = mux
		browserConfig["destructionReleasePath"] = releasePath
	} else {
		close(startDestruction)
	}
	server.StartTLS()
	if spaces.Retrier != nil {
		retrievalDone := make(chan struct{})
		go func() {
			defer close(retrievalDone)
			spaces.RunRetrievalOperations(ctx)
		}()
		defer func() { cancel(); <-retrievalDone }()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		spaces.RunCloseOperations(ctx)
	}()
	defer func() { cancel(); <-done }()
	if spaces.Destroyer != nil {
		destroyDone := make(chan struct{})
		go func() {
			defer close(destroyDone)
			select {
			case <-ctx.Done():
				return
			case <-startDestruction:
				spaces.RunDestructionOperations(ctx)
			}
		}()
		defer func() { cancel(); <-destroyDone }()
	}

	browserConfig["portalOrigin"] = cfg.Origin
	browserConfig["idpOrigin"] = issuer.URL
	browserConfig["environmentSuffix"] = "." + provider.AppDomain
	browserConfig["fixtureSubjects"] = subjects
	browserConfig["localFixture"], browserConfig["isolated"] = true, true
	data, err = json.Marshal(browserConfig)
	if err != nil {
		t.Fatal(err)
	}
	resolvedConfig := filepath.Join(t.TempDir(), "browser.json")
	if err := os.WriteFile(resolvedConfig, data, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "node", "scripts/acceptance/ben-a01.mjs", "--operations-exit", resolvedConfig, evidence)
	cmd.Dir = "../../../.."
	output, err := cmd.CombinedOutput()
	t.Logf("%s", output)
	if err != nil {
		t.Fatal(err)
	}
}
