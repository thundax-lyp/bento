// Package config reads shared Bento configuration and provides runtime defaults.
package config

import (
	"fmt"
	"time"
)

type Key int

const (
	Startup Key = iota
	HTTPReadHeader
	HTTPIdle
	OIDCState
	PortalSession
	OIDCRequest
	AuthQuery
	InitialProvision
	GatewayBinding
	GatewayDial
	GatewayKeepAlive
	GatewayIdleConnection
	GatewayTLS
	GatewayHeaders
	GatewayAuthQuery
	GatewayQuotaQuery
	GrantCleanupInterval
	GrantCleanupTimeout
	OperationInterval
	OperationCycle
	OperationRetry
	Close
	Reopen
	FenceAge
	FenceObserver
	ExitDisconnect
	ExitMountWait
	RetrievalRequest
	RetrievalAudit
	RetrievalInterval
	RetrievalCycle
	RetrievalExecute
	RetrievalReconcile
	RetrievalCleanup
	RetrievalPoll
	RetrievalRetry
	RetrievalJobTTL
	DestructionConfirmTTL
	DestructionRequest
	DestructionExecute
	ConfirmationAge
)

var settings = [...]struct {
	env      string
	fallback time.Duration
}{
	Startup:               {"BENTO_STARTUP_TIMEOUT", 20 * time.Second},
	HTTPReadHeader:        {"BENTO_HTTP_READ_HEADER_TIMEOUT", 5 * time.Second},
	HTTPIdle:              {"BENTO_HTTP_IDLE_TIMEOUT", 60 * time.Second},
	OIDCState:             {"BENTO_OIDC_STATE_TTL", 5 * time.Minute},
	PortalSession:         {"BENTO_PORTAL_SESSION_TTL", 8 * time.Hour},
	OIDCRequest:           {"BENTO_OIDC_REQUEST_TIMEOUT", 10 * time.Second},
	AuthQuery:             {"BENTO_AUTH_QUERY_TIMEOUT", 3 * time.Second},
	InitialProvision:      {"BENTO_WORKSPACE_INITIAL_PROVISION_TIMEOUT", 20 * time.Second},
	GatewayBinding:        {"BENTO_GATEWAY_BINDING_TIMEOUT", 15 * time.Second},
	GatewayDial:           {"BENTO_GATEWAY_DIAL_TIMEOUT", 30 * time.Second},
	GatewayKeepAlive:      {"BENTO_GATEWAY_TCP_KEEPALIVE", 30 * time.Second},
	GatewayIdleConnection: {"BENTO_GATEWAY_IDLE_CONNECTION_TIMEOUT", 90 * time.Second},
	GatewayTLS:            {"BENTO_GATEWAY_TLS_HANDSHAKE_TIMEOUT", 10 * time.Second},
	GatewayHeaders:        {"BENTO_GATEWAY_RESPONSE_HEADER_TIMEOUT", 0},
	GatewayAuthQuery:      {"BENTO_GATEWAY_AUTH_QUERY_TIMEOUT", 3 * time.Second},
	GatewayQuotaQuery:     {"BENTO_GATEWAY_QUOTA_QUERY_TIMEOUT", 3 * time.Second},
	GrantCleanupInterval:  {"BENTO_GATEWAY_GRANT_CLEANUP_INTERVAL", time.Minute},
	GrantCleanupTimeout:   {"BENTO_GATEWAY_GRANT_CLEANUP_TIMEOUT", 10 * time.Second},
	OperationInterval:     {"BENTO_WORKSPACE_WORKER_INTERVAL", time.Second},
	OperationCycle:        {"BENTO_WORKSPACE_WORKER_TIMEOUT", 25 * time.Second},
	OperationRetry:        {"BENTO_WORKSPACE_OPERATION_RETRY_DELAY", 5 * time.Second},
	Close:                 {"BENTO_WORKSPACE_CLOSE_TIMEOUT", 20 * time.Second},
	Reopen:                {"BENTO_WORKSPACE_REOPEN_TIMEOUT", 20 * time.Second},
	FenceAge:              {"BENTO_FENCE_EVIDENCE_MAX_AGE", 30 * time.Second},
	FenceObserver:         {"BENTO_FENCE_OBSERVER_TIMEOUT", 25 * time.Second},
	ExitMountWait:         {"BENTO_WORKSPACE_EXIT_MOUNT_WAIT", 45 * time.Second},
	ExitDisconnect:        {"BENTO_WORKSPACE_EXIT_DISCONNECT_TIMEOUT", 3 * time.Second},
	RetrievalRequest:      {"BENTO_RETRIEVAL_REQUEST_TIMEOUT", 10 * time.Second},
	RetrievalAudit:        {"BENTO_RETRIEVAL_AUDIT_TIMEOUT", 2 * time.Second},
	RetrievalInterval:     {"BENTO_RETRIEVAL_WORKER_INTERVAL", time.Second},
	RetrievalCycle:        {"BENTO_RETRIEVAL_WORKER_TIMEOUT", 3 * time.Minute},
	RetrievalExecute:      {"BENTO_RETRIEVAL_EXECUTION_TIMEOUT", 2 * time.Minute},
	RetrievalReconcile:    {"BENTO_RETRIEVAL_RECONCILE_TIMEOUT", 5 * time.Second},
	RetrievalCleanup:      {"BENTO_RETRIEVAL_CLEANUP_TIMEOUT", 15 * time.Second},
	RetrievalPoll:         {"BENTO_RETRIEVAL_POLL_INTERVAL", 500 * time.Millisecond},
	RetrievalRetry:        {"BENTO_RETRIEVAL_CLEANUP_RETRY_DELAY", 5 * time.Second},
	RetrievalJobTTL:       {"BENTO_RETRIEVAL_JOB_TTL", 30 * time.Second},
	DestructionConfirmTTL: {"BENTO_DESTRUCTION_CONFIRMATION_TTL", 5 * time.Minute},
	DestructionRequest:    {"BENTO_DESTRUCTION_REQUEST_TIMEOUT", 3 * time.Second},
	ConfirmationAge:       {"BENTO_WORKSPACE_CONFIRMATION_REMINDER_AFTER", 15 * time.Minute},
	DestructionExecute:    {"BENTO_DESTRUCTION_EXECUTION_TIMEOUT", 20 * time.Second},
}

// Timing is immutable after loading. A zero Timing uses the runtime defaults.
type Timing struct{ values *[len(settings)]time.Duration }

func (c Timing) Get(key Key) time.Duration {
	if c.values == nil {
		return settings[key].fallback
	}
	return c.values[key]
}

func LoadTiming(getenv func(string) string) (Timing, error) {
	var values [len(settings)]time.Duration
	for i, setting := range settings {
		values[i] = setting.fallback
		if raw := getenv(setting.env); raw != "" {
			value, err := time.ParseDuration(raw)
			if err != nil || value < 0 || (value == 0 && Key(i) != GatewayHeaders) || value%time.Millisecond != 0 {
				return Timing{}, fmt.Errorf("%s must be a positive whole-millisecond duration (only the Gateway response header timeout can be zero)", setting.env)
			}
			switch Key(i) {
			case OIDCState, PortalSession:
				if value%time.Second != 0 {
					return Timing{}, fmt.Errorf("%s must be a positive whole-second duration", setting.env)
				}
			case RetrievalExecute, RetrievalJobTTL:
				if value%time.Second != 0 || value > setting.fallback {
					return Timing{}, fmt.Errorf("%s must be a whole-second duration within the retrieval Job admission ceiling (%s)", setting.env, setting.fallback)
				}
			}
			values[i] = value
		}
	}
	return Timing{values: &values}, nil
}
