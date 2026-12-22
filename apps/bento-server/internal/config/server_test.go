package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
	key := Identity{Issuer: issuer, Subject: "alice"}
	if cfg.Members[key] != "a" || cfg.Listen != "127.0.0.1:8080" || cfg.Kubernetes.Port != 3000 ||
		cfg.ConnectionLimit != 6 || cfg.Kubernetes.Context != "sandbox" || cfg.PortalHost != "portal.example.test" || cfg.Kubernetes.FenceNamespace != "" || cfg.Kubernetes.RBDProofNamespace != "" {
		t.Fatal("configured members, defaults, and sandbox context were not preserved")
	}
	if cfg.GatewayTiming.TicketTTL != time.Minute || cfg.GatewayTiming.SessionTTL != 8*time.Hour ||
		cfg.GatewayTiming.ExchangeTimeout != 10*time.Second || cfg.GatewayTiming.ConnectionCheckInterval != 10*time.Second {
		t.Fatalf("unexpected Gateway defaults: %+v", cfg.GatewayTiming)
	}
	for name, value := range map[string]string{
		"BENTO_DATABASE_URL": "", "BENTO_PORTAL_ORIGIN": "https://b.workspace.example.test",
		"BENTO_OIDC_ISSUER": "http://idp.example.test", "BENTO_ENV_DOMAIN": "*.example.test",
		"BENTO_DSH_PORT": "65536", "BENTO_MEMBER_CONNECTION_LIMIT": "0", "BENTO_WORKSPACE_ACCESS_MODE": "ReadWriteMany",
		"BENTO_FENCE_EVIDENCE_NAMESPACE": "Invalid/Namespace",
		"BENTO_OPERATOR_MEMBER_IDS":      "not-approved", "BENTO_WORKSPACE_RETENTION": "0s",
		"BENTO_GATEWAY_TICKET_TTL": "0s", "BENTO_GATEWAY_SESSION_TTL": "bad",
		"BENTO_GATEWAY_EXCHANGE_TIMEOUT": "500ms", "BENTO_GATEWAY_CONNECTION_CHECK_INTERVAL": "-1s",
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
	env["BENTO_DESTRUCTION_TWO_OPERATORS"] = "true"
	if _, err := loadConfig(getenv); err == nil {
		t.Fatal("two operators without destruction configuration")
	}
	env["BENTO_DESTRUCTION_EVIDENCE_NAMESPACE"] = "evidence"
	env["BENTO_DESTRUCTION_KUBECONFIG"] = "/test/deleter"
	env["BENTO_DESTRUCTION_KUBE_CONTEXT"] = "sandbox"
	if dual, err := loadConfig(getenv); err != nil || dual.Destruction == nil || !dual.Destruction.TwoOperators {
		t.Fatalf("two operators: %v", err)
	}
	for _, name := range []string{"BENTO_DESTRUCTION_TWO_OPERATORS", "BENTO_DESTRUCTION_EVIDENCE_NAMESPACE", "BENTO_DESTRUCTION_KUBECONFIG", "BENTO_DESTRUCTION_KUBE_CONTEXT"} {
		delete(env, name)
	}
	env["BENTO_MEMBER_CONNECTION_LIMIT"] = "3"
	env["BENTO_OPERATOR_MEMBER_IDS"] = "a"
	env["BENTO_WORKSPACE_RETENTION"] = "45s"
	if configured, err := loadConfig(getenv); err != nil || !configured.Operators["a"] || configured.Retention != 45*time.Second || configured.ConnectionLimit != 3 {
		t.Fatalf("operator, retention or connection limit was not configured: %v", err)
	}
	env["BENTO_GATEWAY_TICKET_TTL"] = "13s"
	env["BENTO_GATEWAY_SESSION_TTL"] = "24s"
	env["BENTO_GATEWAY_EXCHANGE_TIMEOUT"] = "3s"
	env["BENTO_GATEWAY_CONNECTION_CHECK_INTERVAL"] = "2s"
	configured, err := loadConfig(getenv)
	if err != nil || configured.GatewayTiming.TicketTTL != 13*time.Second || configured.GatewayTiming.SessionTTL != 24*time.Second ||
		configured.GatewayTiming.ExchangeTimeout != 3*time.Second || configured.GatewayTiming.ConnectionCheckInterval != 2*time.Second {
		t.Fatalf("unexpected Gateway timing overrides: %+v (%v)", configured.GatewayTiming, err)
	}
	env["BENTO_FENCE_EVIDENCE_NAMESPACE"] = "bento-fence"
	if configured, err := loadConfig(getenv); err != nil || configured.Kubernetes.FenceNamespace != "bento-fence" {
		t.Fatalf("configured fence namespace did not enable receipt lookup: %v", err)
	}
	for _, ns := range []string{"bento", "bento-fence", "bad/name"} {
		env["BENTO_RBD_PROOF_NAMESPACE"] = ns
		if _, err := loadConfig(getenv); err == nil {
			t.Fatalf("accepted unsafe proof namespace %q", ns)
		}
	}
	env["BENTO_RBD_PROOF_NAMESPACE"] = "independent-proof"
	if c, err := loadConfig(getenv); err != nil || c.Kubernetes.RBDProofNamespace != "independent-proof" {
		t.Fatalf("independent proof namespace: %v", err)
	}
	delete(env, "BENTO_RBD_PROOF_NAMESPACE")

	if err := os.WriteFile(file, []byte(`[{"issuer":"`+issuer+`","subject":"alice","memberId":"a"},{"issuer":"`+issuer+`","subject":"bob","memberId":"a"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(getenv); err == nil {
		t.Fatal("duplicate member ID accepted")
	}
}
