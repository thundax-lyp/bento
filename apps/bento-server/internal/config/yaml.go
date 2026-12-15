package config

import (
	"errors"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
)

// Each ordinary field has one YAML path and one legacy environment name.
// Secrets intentionally have no YAML field.
var yamlConfigFields = map[string]map[string]string{
	"platform": {
		"listen_addr":              "BENTO_LISTEN_ADDR",
		"portal_origin":            "BENTO_PORTAL_ORIGIN",
		"env_domain":               "BENTO_ENV_DOMAIN",
		"startup_timeout":          "BENTO_STARTUP_TIMEOUT",
		"http_read_header_timeout": "BENTO_HTTP_READ_HEADER_TIMEOUT",
		"http_idle_timeout":        "BENTO_HTTP_IDLE_TIMEOUT",
	},
	"identity": {
		"oidc_issuer":          "BENTO_OIDC_ISSUER",
		"oidc_client_id":       "BENTO_OIDC_CLIENT_ID",
		"members_file":         "BENTO_MEMBERS_FILE",
		"operator_member_ids":  "BENTO_OPERATOR_MEMBER_IDS",
		"oidc_state_ttl":       "BENTO_OIDC_STATE_TTL",
		"portal_session_ttl":   "BENTO_PORTAL_SESSION_TTL",
		"oidc_request_timeout": "BENTO_OIDC_REQUEST_TIMEOUT",
		"auth_query_timeout":   "BENTO_AUTH_QUERY_TIMEOUT",
	},
	"workspace": {
		"local_provider_socket":     "BENTO_LOCAL_PROVIDER_SOCKET",
		"local_embed_proxy_port":    "BENTO_LOCAL_EMBED_PROXY_PORT",
		"kubeconfig":                "BENTO_KUBECONFIG",
		"kube_context":              "BENTO_KUBE_CONTEXT",
		"kube_namespace":            "BENTO_KUBE_NAMESPACE",
		"sandbox_template":          "BENTO_SANDBOX_TEMPLATE",
		"dsh_image":                 "BENTO_DSH_IMAGE",
		"dsh_port":                  "BENTO_DSH_PORT",
		"runtime_class":             "BENTO_RUNTIME_CLASS",
		"storage_class":             "BENTO_STORAGE_CLASS",
		"capacity":                  "BENTO_WORKSPACE_CAPACITY",
		"access_mode":               "BENTO_WORKSPACE_ACCESS_MODE",
		"pdf_max_bytes":             "BENTO_PDF_MAX_BYTES",
		"pdf_workspace_quota_bytes": "BENTO_PDF_WORKSPACE_QUOTA_BYTES",
		"initial_provision_timeout": "BENTO_WORKSPACE_INITIAL_PROVISION_TIMEOUT",
	},
	"gateway": {
		"ticket_ttl":                "BENTO_GATEWAY_TICKET_TTL",
		"exchange_timeout":          "BENTO_GATEWAY_EXCHANGE_TIMEOUT",
		"session_ttl":               "BENTO_GATEWAY_SESSION_TTL",
		"connection_check_interval": "BENTO_GATEWAY_CONNECTION_CHECK_INTERVAL",
		"member_connection_limit":   "BENTO_MEMBER_CONNECTION_LIMIT",
		"binding_timeout":           "BENTO_GATEWAY_BINDING_TIMEOUT",
		"dial_timeout":              "BENTO_GATEWAY_DIAL_TIMEOUT",
		"tcp_keepalive":             "BENTO_GATEWAY_TCP_KEEPALIVE",
		"idle_connection_timeout":   "BENTO_GATEWAY_IDLE_CONNECTION_TIMEOUT",
		"tls_handshake_timeout":     "BENTO_GATEWAY_TLS_HANDSHAKE_TIMEOUT",
		"response_header_timeout":   "BENTO_GATEWAY_RESPONSE_HEADER_TIMEOUT",
		"auth_query_timeout":        "BENTO_GATEWAY_AUTH_QUERY_TIMEOUT",
		"quota_query_timeout":       "BENTO_GATEWAY_QUOTA_QUERY_TIMEOUT",
		"grant_cleanup_interval":    "BENTO_GATEWAY_GRANT_CLEANUP_INTERVAL",
		"grant_cleanup_timeout":     "BENTO_GATEWAY_GRANT_CLEANUP_TIMEOUT",
	},
	"lifecycle": {
		"fence_evidence_namespace": "BENTO_FENCE_EVIDENCE_NAMESPACE",
		"reminder_after":           "BENTO_WORKSPACE_CONFIRMATION_REMINDER_AFTER",
		"worker_interval":          "BENTO_WORKSPACE_WORKER_INTERVAL",
		"worker_timeout":           "BENTO_WORKSPACE_WORKER_TIMEOUT",
		"operation_retry_delay":    "BENTO_WORKSPACE_OPERATION_RETRY_DELAY",
		"close_timeout":            "BENTO_WORKSPACE_CLOSE_TIMEOUT",
		"reopen_timeout":           "BENTO_WORKSPACE_REOPEN_TIMEOUT",
		"fence_evidence_max_age":   "BENTO_FENCE_EVIDENCE_MAX_AGE",
		"fence_observer_timeout":   "BENTO_FENCE_OBSERVER_TIMEOUT",
	},
	"operations": {
		"allocation_error_threshold": "BENTO_ALERT_ALLOCATION_THRESHOLD",
		"capacity_percent":           "BENTO_ALERT_CAPACITY_PERCENT",
	},
	"exit": {
		"retention":               "BENTO_WORKSPACE_RETENTION",
		"mount_wait":              "BENTO_WORKSPACE_EXIT_MOUNT_WAIT",
		"exit_disconnect_timeout": "BENTO_WORKSPACE_EXIT_DISCONNECT_TIMEOUT",
	},
	"retrieval": {
		"kubeconfig":          "BENTO_RETRIEVAL_KUBECONFIG",
		"kube_context":        "BENTO_RETRIEVAL_KUBE_CONTEXT",
		"image":               "BENTO_RETRIEVAL_IMAGE",
		"request_timeout":     "BENTO_RETRIEVAL_REQUEST_TIMEOUT",
		"audit_timeout":       "BENTO_RETRIEVAL_AUDIT_TIMEOUT",
		"worker_interval":     "BENTO_RETRIEVAL_WORKER_INTERVAL",
		"worker_timeout":      "BENTO_RETRIEVAL_WORKER_TIMEOUT",
		"execution_timeout":   "BENTO_RETRIEVAL_EXECUTION_TIMEOUT",
		"reconcile_timeout":   "BENTO_RETRIEVAL_RECONCILE_TIMEOUT",
		"cleanup_timeout":     "BENTO_RETRIEVAL_CLEANUP_TIMEOUT",
		"poll_interval":       "BENTO_RETRIEVAL_POLL_INTERVAL",
		"cleanup_retry_delay": "BENTO_RETRIEVAL_CLEANUP_RETRY_DELAY",
		"job_ttl":             "BENTO_RETRIEVAL_JOB_TTL",
	},
	"destruction": {
		"evidence_namespace": "BENTO_DESTRUCTION_EVIDENCE_NAMESPACE",
		"two_operators":      "BENTO_DESTRUCTION_TWO_OPERATORS",
		"kubeconfig":         "BENTO_DESTRUCTION_KUBECONFIG",
		"kube_context":       "BENTO_DESTRUCTION_KUBE_CONTEXT",
		"confirmation_ttl":   "BENTO_DESTRUCTION_CONFIRMATION_TTL",
		"request_timeout":    "BENTO_DESTRUCTION_REQUEST_TIMEOUT",
		"execution_timeout":  "BENTO_DESTRUCTION_EXECUTION_TIMEOUT",
	},
}

// ReadYAML reads ordinary deployment fields and rejects conflicts with ENV.
func ReadYAML(reader io.Reader, lookup func(string) (string, bool)) (map[string]string, error) {
	decoder := yaml.NewDecoder(reader)
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("decode YAML: %w", err)
	}
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		return nil, errors.New("expected exactly one YAML document")
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("expected a mapping of configuration groups")
	}

	values := make(map[string]string)
	groups := document.Content[0].Content
	seenGroups := make(map[string]bool)
	for i := 0; i < len(groups); i += 2 {
		group, body := groups[i], groups[i+1]
		fields, ok := yamlConfigFields[group.Value]
		if !ok || group.Kind != yaml.ScalarNode || group.Tag != "!!str" {
			return nil, fmt.Errorf("unknown configuration group %q", group.Value)
		}
		if seenGroups[group.Value] {
			return nil, fmt.Errorf("duplicate configuration group %q", group.Value)
		}
		seenGroups[group.Value] = true
		if body.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s must be a mapping", group.Value)
		}
		for j := 0; j < len(body.Content); j += 2 {
			field, value := body.Content[j], body.Content[j+1]
			name, ok := fields[field.Value]
			fieldPath := group.Value + "." + field.Value
			if !ok || field.Kind != yaml.ScalarNode || field.Tag != "!!str" {
				return nil, fmt.Errorf("unknown configuration field %q", fieldPath)
			}
			if _, duplicate := values[name]; duplicate {
				return nil, fmt.Errorf("duplicate configuration field %q", fieldPath)
			}
			if _, exists := lookup(name); exists {
				return nil, fmt.Errorf("%s conflicts with environment variable %s", fieldPath, name)
			}
			if value.Kind != yaml.ScalarNode || (value.Tag != "!!str" && value.Tag != "!!int") || value.Value == "" {
				return nil, fmt.Errorf("%s must be a nonempty string or integer", fieldPath)
			}
			values[name] = value.Value
		}
	}
	return values, nil
}
