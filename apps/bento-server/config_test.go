package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

func TestLoadConfig(t *testing.T) {
	const issuer = "https://idp.example.test/realms/bento"
	file := filepath.Join(t.TempDir(), "members.json")
	if err := os.WriteFile(file, []byte(`[{"issuer":"`+issuer+`","subject":"alice","memberId":"a"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"BENTO_DATABASE_URL": "postgres://example", "BENTO_PORTAL_ORIGIN": "https://portal.example.test",
		"BENTO_OIDC_ISSUER": issuer, "BENTO_OIDC_CLIENT_ID": "client", "BENTO_OIDC_CLIENT_SECRET": "secret",
		"BENTO_MEMBERS_FILE": file, "BENTO_ENV_DOMAIN": "workspace.example.test", "BENTO_KUBECONFIG": "/test/kubeconfig",
		"BENTO_KUBE_CONTEXT": "sandbox", "BENTO_KUBE_NAMESPACE": "bento", "BENTO_SANDBOX_TEMPLATE": "dsh-v1",
		"BENTO_DSH_IMAGE": "dsh:test", "BENTO_STORAGE_CLASS": "test", "BENTO_WORKSPACE_CAPACITY": "1Gi",
	}
	getenv := func(k string) string { return env[k] }
	cfg, err := loadConfig(getenv)
	if err != nil {
		t.Fatal(err)
	}
	key := auth.Identity{Issuer: issuer, Subject: "alice"}
	if cfg.members[key] != "a" || cfg.listen != "127.0.0.1:8080" || cfg.kubernetes.Port != 3000 ||
		cfg.connectionLimit != 6 || cfg.kubernetes.Context != "sandbox" || cfg.portalHost != "portal.example.test" || cfg.kubernetes.ProbeFence != nil {
		t.Fatal("configured members, defaults, and sandbox context were not preserved")
	}
	for name, value := range map[string]string{
		"BENTO_DATABASE_URL": "", "BENTO_PORTAL_ORIGIN": "https://b.workspace.example.test",
		"BENTO_OIDC_ISSUER": "http://idp.example.test", "BENTO_ENV_DOMAIN": "*.example.test",
		"BENTO_DSH_PORT": "65536", "BENTO_MEMBER_CONNECTION_LIMIT": "0", "BENTO_WORKSPACE_ACCESS_MODE": "ReadWriteMany",
		"BENTO_FENCE_EVIDENCE_NAMESPACE": "Invalid/Namespace",
		"BENTO_OPERATOR_MEMBER_IDS":      "not-approved", "BENTO_WORKSPACE_RETENTION": "0s",
	} {
		t.Run(name, func(t *testing.T) {
			previous := env[name]
			env[name] = value
			defer func() { env[name] = previous }()
			if _, err := loadConfig(getenv); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
	env["BENTO_MEMBER_CONNECTION_LIMIT"] = "3"
	env["BENTO_OPERATOR_MEMBER_IDS"] = "a"
	env["BENTO_WORKSPACE_RETENTION"] = "45s"
	if configured, err := loadConfig(getenv); err != nil || !configured.operators["a"] || configured.retention != 45*time.Second || configured.connectionLimit != 3 {
		t.Fatalf("operator, retention or connection limit was not configured: %v", err)
	}
	env["BENTO_FENCE_EVIDENCE_NAMESPACE"] = "bento-fence"
	if configured, err := loadConfig(getenv); err != nil || configured.kubernetes.ProbeFence == nil {
		t.Fatalf("configured fence namespace did not enable receipt lookup: %v", err)
	}
	if err := os.WriteFile(file, []byte(`[{"issuer":"`+issuer+`","subject":"alice","memberId":"a"},{"issuer":"`+issuer+`","subject":"bob","memberId":"a"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(getenv); err == nil {
		t.Fatal("duplicate member ID accepted")
	}
}

func TestHostRouter(t *testing.T) {
	portal := http.NewServeMux()
	portal.HandleFunc("GET /login", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("portal")) })
	proxy := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("environment")) })
	handler := hostRouter("portal.example.test", "workspace.example.test", portal, proxy)
	for addr, want := range map[string]string{
		"portal.example.test/login": "portal", "workspace-1.workspace.example.test/_bento/entry": "environment",
		"workspace-1.workspace.example.test/login": "environment", "portal.example.test/_bento/entry": "",
		"workspace.example.test/login": "", "a.b.workspace.example.test/login": "", "a.workspace.example.test.evil.test/login": "",
	} {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "https://"+addr, nil))
		if want == "" && out.Code == http.StatusNotFound {
			continue
		}
		if want == "" || out.Code != http.StatusOK || strings.TrimSpace(out.Body.String()) != want {
			t.Errorf("%s returned %d %q", addr, out.Code, out.Body.String())
		}
	}
}
