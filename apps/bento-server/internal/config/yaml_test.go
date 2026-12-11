package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadDeploymentYAML(t *testing.T) {
	dir := t.TempDir()
	members := filepath.Join(dir, "members.json")
	if err := os.WriteFile(members, []byte(`[{"issuer":"https://idp.example.test","subject":"alice","memberId":"a"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "bento.yaml")
	body := fmt.Sprintf(`platform:
  portal_origin: https://portal.example.test
  env_domain: workspace.example.test
identity:
  oidc_issuer: https://idp.example.test
  oidc_client_id: bento
  members_file: %q
  oidc_state_ttl: 15s
workspace:
  kubeconfig: /run/bento/kubeconfig
  kube_context: sandbox
  kube_namespace: bento-sandbox
  sandbox_template: dsh
  dsh_image: bento-dsh:test
  storage_class: test
  capacity: 1Gi
  pdf_max_bytes: 65536
  pdf_workspace_quota_bytes: 131072
gateway:
  ticket_ttl: 8s
exit:
  retention: 90s
retrieval:
  execution_timeout: 30s
`, members)
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(body)
	env := map[string]string{
		"BENTO_CONFIG_FILE": path, "BENTO_DATABASE_URL": "postgres://example",
		"BENTO_OIDC_CLIENT_SECRET": "test-secret", "BENTO_MEMBER_CONNECTION_LIMIT": "4",
	}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	cfg, err := Load(lookup)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL != env["BENTO_DATABASE_URL"] || cfg.ClientSecret != "test-secret" ||
		cfg.ConnectionLimit != 4 || cfg.Listen != "127.0.0.1:8080" ||
		cfg.Kubernetes.PDFMaxBytes != 65536 || cfg.Kubernetes.PDFWorkspaceQuotaBytes != 131072 ||
		cfg.GatewayTiming.TicketTTL != 8*time.Second || cfg.Retention != 90*time.Second ||
		cfg.Timeouts.Get(OIDCState) != 15*time.Second || cfg.Timeouts.Get(RetrievalExecute) != 30*time.Second {
		t.Fatal("YAML, environment, and defaults did not reach the runtime configuration")
	}

	env["BENTO_GATEWAY_TICKET_TTL"] = ""
	if _, err := Load(lookup); err == nil || !strings.Contains(err.Error(), "gateway.ticket_ttl conflicts") {
		t.Fatalf("expected conflict even for an explicitly empty ENV, got %v", err)
	}
	delete(env, "BENTO_GATEWAY_TICKET_TTL")

	for _, test := range []struct{ old, value, err string }{
		{"pdf_max_bytes: 65536", "pdf_max_bytes: 131073", "BENTO_PDF_MAX_BYTES must not exceed"},
		{"execution_timeout: 30s", "execution_timeout: 121s", "retrieval Job admission ceiling"},
		{"oidc_state_ttl: 15s", "oidc_state_ttl: 15", "BENTO_OIDC_STATE_TTL"},
	} {
		write(strings.Replace(body, test.old, test.value, 1))
		if _, err := Load(lookup); err == nil || !strings.Contains(err.Error(), test.err) {
			t.Errorf("%s: expected %q, got %v", test.value, test.err, err)
		}
	}
}

func TestYAMLConfigRejectsUnrecognizedOrAmbiguousValues(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"gateway: {unknown_ttl: 3s}", "unknown configuration field"},
		{"identity: {oidc_client_secret: forbidden}", "unknown configuration field"},
		{"platform: {database_url: forbidden}", "unknown configuration field"},
		{"unknown: {}", "unknown configuration group"},
		{"gateway: {ticket_ttl: 3s, ticket_ttl: 4s}", "duplicate configuration field"},
		{"gateway: {}\ngateway: {}", "duplicate configuration group"},
		{"gateway: [3s]", "must be a mapping"},
		{"gateway: {ticket_ttl: null}", "must be a nonempty string or integer"},
		{"gateway: {}\n---\nexit: {}", "exactly one YAML document"},
	} {
		if _, err := ReadYAML(strings.NewReader(test.input), func(string) (string, bool) { return "", false }); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q: expected %q, got %v", test.input, test.want, err)
		}
	}
}

func TestYAMLExamples(t *testing.T) {
	for _, name := range []string{"production", "test"} {
		t.Run(name, func(t *testing.T) {
			file, err := os.Open(filepath.Join("..", "..", "..", "..", "config", "bento."+name+".example.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if _, err := ReadYAML(file, func(string) (string, bool) { return "", false }); err != nil {
				t.Fatal(err)
			}
		})
	}
}
