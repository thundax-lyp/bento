package config

import (
	"strings"
	"testing"
	"time"
)

func TestDeploymentOverrides(t *testing.T) {
	var defaults Timing
	if defaults.Get(OIDCState) != 5*time.Minute || defaults.Get(RetrievalExecute) != 2*time.Minute ||
		defaults.Get(ExitMountWait) != 45*time.Second || defaults.Get(GatewayHeaders) != 0 {
		t.Fatal("runtime defaults changed")
	}

	env := map[string]string{
		"BENTO_OIDC_STATE_TTL": "15s", "BENTO_WORKSPACE_WORKER_INTERVAL": "500ms",
		"BENTO_WORKSPACE_OPERATION_RETRY_DELAY": "250ms", "BENTO_FENCE_EVIDENCE_MAX_AGE": "10s",
		"BENTO_RETRIEVAL_EXECUTION_TIMEOUT": "30s", "BENTO_DESTRUCTION_CONFIRMATION_TTL": "15s",
		"BENTO_GATEWAY_RESPONSE_HEADER_TIMEOUT": "0s", "BENTO_WORKSPACE_EXIT_MOUNT_WAIT": "12s",
	}
	cfg, err := LoadTiming(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[Key]time.Duration{
		OIDCState: 15 * time.Second, OperationInterval: 500 * time.Millisecond, OperationRetry: 250 * time.Millisecond,
		FenceAge: 10 * time.Second, RetrievalExecute: 30 * time.Second, DestructionConfirmTTL: 15 * time.Second,
		ExitMountWait: 12 * time.Second, GatewayHeaders: 0, PortalSession: 8 * time.Hour,
	} {
		if got := cfg.Get(key); got != want {
			t.Errorf("%s: got %v, want %v", settings[key].env, got, want)
		}
	}
}

func TestRejectInvalidDeploymentOverrides(t *testing.T) {
	for key, value := range map[string]string{
		"BENTO_WORKSPACE_EXIT_MOUNT_WAIT": "0s", "BENTO_PORTAL_SESSION_TTL": "250ms", "BENTO_WORKSPACE_WORKER_INTERVAL": "0s",
		"BENTO_RETRIEVAL_EXECUTION_TIMEOUT": "121s", "BENTO_RETRIEVAL_JOB_TTL": "31s",
		"BENTO_GATEWAY_RESPONSE_HEADER_TIMEOUT": "-1s", "BENTO_FENCE_EVIDENCE_MAX_AGE": "invalid",
	} {
		t.Run(key, func(t *testing.T) {
			_, err := LoadTiming(func(name string) string {
				if name == key {
					return value
				}
				return ""
			})
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("expected configuration error for %s, got %v", key, err)
			}
		})
	}
}
