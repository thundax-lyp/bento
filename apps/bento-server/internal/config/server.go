package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Timeouts                                Timing
	Listen, DatabaseURL, Origin, PortalHost string
	Issuer, ClientID, ClientSecret          string
	Members                                 map[Identity]string
	Operators                               map[string]bool
	Kubernetes                              Kubernetes
	LocalProviderSocket                     string
	LocalEmbedProxyPort                     int
	GatewayTiming                           GatewayTiming
	ConnectionLimit                         int
	AlertAllocationThreshold                int
	AlertCapacityPercent                    int
	AlertWebhook                            string
	Retention                               time.Duration
	Retrieval                               *Retrieval
	Destruction                             *Destruction
}

type Identity struct{ Issuer, Subject string }

type Kubernetes struct {
	Kubeconfig, Context, Namespace                string
	Template, Image, RuntimeClass                 string
	StorageClass, Capacity, AppDomain, AccessMode string
	Port                                          int
	PDFMaxBytes, PDFWorkspaceQuotaBytes           int64
	FenceNamespace                                string
}

type Retrieval struct{ Kubeconfig, Context, Image string }

type Destruction struct {
	Namespace, Kubeconfig, Context, HostPathMeterNamespace string
	TwoOperators                                           bool
}

const (
	DefaultTicketTTL               = time.Minute
	DefaultSessionTTL              = 8 * time.Hour
	DefaultExchangeTimeout         = 10 * time.Second
	DefaultConnectionCheckInterval = 10 * time.Second
)

type GatewayTiming struct {
	TicketTTL, SessionTTL, ExchangeTimeout, ConnectionCheckInterval time.Duration
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func EnvironmentHost(host, domain string) bool {
	label, ok := strings.CutSuffix(host, "."+domain)
	return ok && dnsLabel.MatchString(label)
}

func Load(lookup func(string) (string, bool)) (Config, error) {
	getenv := func(name string) string {
		value, _ := lookup(name)
		return value
	}
	path := getenv("BENTO_CONFIG_FILE")
	if path == "" {
		return loadConfig(getenv)
	}
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open BENTO_CONFIG_FILE: %w", err)
	}
	defer file.Close()
	values, err := ReadYAML(file, lookup)
	if err != nil {
		return Config{}, fmt.Errorf("BENTO_CONFIG_FILE: %w", err)
	}
	return loadConfig(func(name string) string {
		if value, ok := values[name]; ok {
			return value
		}
		return getenv(name)
	})
}

func loadConfig(getenv func(string) string) (Config, error) {
	timeouts, err := LoadTiming(getenv)
	if err != nil {
		return Config{}, err
	}
	required := strings.Fields(`BENTO_PORTAL_ORIGIN BENTO_ENV_DOMAIN BENTO_DATABASE_URL
		BENTO_OIDC_ISSUER BENTO_OIDC_CLIENT_ID BENTO_OIDC_CLIENT_SECRET BENTO_MEMBERS_FILE
		BENTO_SANDBOX_TEMPLATE`)
	socket := getenv("BENTO_LOCAL_PROVIDER_SOCKET")
	if socket == "" {
		required = append(required, strings.Fields(`BENTO_KUBECONFIG BENTO_KUBE_CONTEXT BENTO_KUBE_NAMESPACE
			BENTO_DSH_IMAGE BENTO_STORAGE_CLASS BENTO_WORKSPACE_CAPACITY`)...)
	} else if !strings.HasPrefix(socket, "/") {
		return Config{}, errors.New("BENTO_LOCAL_PROVIDER_SOCKET must be an absolute Unix socket path")
	}
	embedPort := 3002
	if raw := getenv("BENTO_LOCAL_EMBED_PROXY_PORT"); raw != "" {
		embedPort, err = strconv.Atoi(raw)
		if err != nil || socket == "" || embedPort < 1 || embedPort > 65535 {
			return Config{}, errors.New("BENTO_LOCAL_EMBED_PROXY_PORT requires a local provider and a valid port")
		}
	}
	for _, key := range required {
		if strings.TrimSpace(getenv(key)) == "" {
			return Config{}, fmt.Errorf("%s is required", key)
		}
	}
	listen := getenv("BENTO_LISTEN_ADDR")
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	if _, _, err := net.SplitHostPort(listen); err != nil {
		return Config{}, errors.New("BENTO_LISTEN_ADDR must be a host:port address")
	}
	origin, domain := getenv("BENTO_PORTAL_ORIGIN"), getenv("BENTO_ENV_DOMAIN")
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || origin != "https://"+u.Host || strings.ToLower(u.Host) != u.Host {
		return Config{}, errors.New("BENTO_PORTAL_ORIGIN must be a lowercase HTTPS origin without a trailing slash")
	}
	if len(domain) > 189 || !strings.Contains(domain, ".") || EnvironmentHost(u.Hostname(), domain) || u.Hostname() == domain {
		return Config{}, errors.New("BENTO_ENV_DOMAIN must be a separate DNS suffix for Workspace hosts")
	}
	for _, label := range strings.Split(domain, ".") {
		if !dnsLabel.MatchString(label) {
			return Config{}, errors.New("BENTO_ENV_DOMAIN contains an invalid DNS label")
		}
	}
	issuer := getenv("BENTO_OIDC_ISSUER")
	idp, err := url.Parse(issuer)
	if err != nil || idp.Hostname() == "" || idp.User != nil || idp.RawQuery != "" || idp.Fragment != "" ||
		(idp.Scheme != "https" && (idp.Scheme != "http" || !loopback(idp.Hostname()))) {
		return Config{}, errors.New("BENTO_OIDC_ISSUER must use HTTPS or a loopback HTTP development address")
	}
	members, err := LoadMembers(getenv("BENTO_MEMBERS_FILE"), issuer)
	if err != nil {
		return Config{}, err
	}
	operators := make(map[string]bool)
	for _, id := range strings.FieldsFunc(getenv("BENTO_OPERATOR_MEMBER_IDS"), func(r rune) bool { return r == ',' }) {
		id = strings.TrimSpace(id)
		known := false
		for _, member := range members {
			if member == id {
				known = true
				break
			}
		}
		if !known {
			return Config{}, errors.New("BENTO_OPERATOR_MEMBER_IDS must identify preapproved members")
		}
		operators[id] = true
	}

	port := 3000
	if raw := getenv("BENTO_DSH_PORT"); raw != "" {
		port, err = strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, errors.New("BENTO_DSH_PORT must be between 1 and 65535")
		}
	}
	mode := getenv("BENTO_WORKSPACE_ACCESS_MODE")
	if mode != "" && mode != "ReadWriteOncePod" && mode != "ReadWriteOnce" {
		return Config{}, errors.New("BENTO_WORKSPACE_ACCESS_MODE must be ReadWriteOncePod or ReadWriteOnce")
	}
	pdfMaxBytes, pdfQuotaBytes := int64(256*1024), int64(1024*1024)
	for _, setting := range []struct {
		key   string
		value *int64
	}{
		{"BENTO_PDF_MAX_BYTES", &pdfMaxBytes},
		{"BENTO_PDF_WORKSPACE_QUOTA_BYTES", &pdfQuotaBytes},
	} {
		if raw := getenv(setting.key); raw != "" {
			size, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || size < 1 || size >= 1<<53-1 || strconv.FormatInt(size, 10) != raw {
				return Config{}, fmt.Errorf("%s must be a positive decimal byte count below 2^53-1", setting.key)
			}
			*setting.value = size
		}
	}
	if pdfMaxBytes > pdfQuotaBytes {
		return Config{}, errors.New("BENTO_PDF_MAX_BYTES must not exceed BENTO_PDF_WORKSPACE_QUOTA_BYTES")
	}

	gatewayTiming := GatewayTiming{
		TicketTTL:               DefaultTicketTTL,
		SessionTTL:              DefaultSessionTTL,
		ExchangeTimeout:         DefaultExchangeTimeout,
		ConnectionCheckInterval: DefaultConnectionCheckInterval,
	}
	for _, setting := range []struct {
		key   string
		value *time.Duration
	}{
		{"BENTO_GATEWAY_TICKET_TTL", &gatewayTiming.TicketTTL},
		{"BENTO_GATEWAY_EXCHANGE_TIMEOUT", &gatewayTiming.ExchangeTimeout},
		{"BENTO_GATEWAY_SESSION_TTL", &gatewayTiming.SessionTTL},
		{"BENTO_GATEWAY_CONNECTION_CHECK_INTERVAL", &gatewayTiming.ConnectionCheckInterval},
	} {
		duration, err := configuredDuration(getenv, setting.key, *setting.value)
		if err != nil {
			return Config{}, err
		}
		*setting.value = duration
	}
	connectionLimit := 6
	if raw := getenv("BENTO_MEMBER_CONNECTION_LIMIT"); raw != "" {
		connectionLimit, err = strconv.Atoi(raw)
		if err != nil || connectionLimit < 1 {
			return Config{}, errors.New("BENTO_MEMBER_CONNECTION_LIMIT must be a positive integer")
		}
	}

	alertAllocationThreshold := 3
	if raw := getenv("BENTO_ALERT_ALLOCATION_THRESHOLD"); raw != "" {
		alertAllocationThreshold, err = strconv.Atoi(raw)
		if err != nil || alertAllocationThreshold < 1 {
			return Config{}, errors.New("BENTO_ALERT_ALLOCATION_THRESHOLD must be a positive integer")
		}
	}
	alertCapacityPercent := 80
	if raw := getenv("BENTO_ALERT_CAPACITY_PERCENT"); raw != "" {
		alertCapacityPercent, err = strconv.Atoi(raw)
		if err != nil || alertCapacityPercent < 1 || alertCapacityPercent > 100 {
			return Config{}, errors.New("BENTO_ALERT_CAPACITY_PERCENT must be between 1 and 100")
		}
	}
	alertWebhook := getenv("BENTO_ALERT_WEBHOOK_URL")
	if alertWebhook != "" {
		hook, err := url.Parse(alertWebhook)
		if err != nil || hook.Hostname() == "" || hook.User != nil || hook.Fragment != "" ||
			(hook.Scheme != "https" && (hook.Scheme != "http" || !loopback(hook.Hostname()))) {
			return Config{}, errors.New("BENTO_ALERT_WEBHOOK_URL must use HTTPS or a loopback HTTP development address")
		}
	}

	fenceNamespace := getenv("BENTO_FENCE_EVIDENCE_NAMESPACE")
	if fenceNamespace != "" && !dnsLabel.MatchString(fenceNamespace) {
		return Config{}, errors.New("BENTO_FENCE_EVIDENCE_NAMESPACE must be a Kubernetes namespace")
	}
	retention, err := configuredDuration(getenv, "BENTO_WORKSPACE_RETENTION", 30*24*time.Hour)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{Timeouts: timeouts,
		Listen: listen, DatabaseURL: getenv("BENTO_DATABASE_URL"), Origin: origin, PortalHost: u.Host,
		Issuer: issuer, ClientID: getenv("BENTO_OIDC_CLIENT_ID"), ClientSecret: getenv("BENTO_OIDC_CLIENT_SECRET"), Members: members,
		Operators: operators, LocalProviderSocket: socket, LocalEmbedProxyPort: embedPort,
		Kubernetes: Kubernetes{FenceNamespace: fenceNamespace,
			Kubeconfig: getenv("BENTO_KUBECONFIG"), Context: getenv("BENTO_KUBE_CONTEXT"), Namespace: getenv("BENTO_KUBE_NAMESPACE"),
			Template: getenv("BENTO_SANDBOX_TEMPLATE"), Image: getenv("BENTO_DSH_IMAGE"), RuntimeClass: getenv("BENTO_RUNTIME_CLASS"),
			StorageClass: getenv("BENTO_STORAGE_CLASS"), Capacity: getenv("BENTO_WORKSPACE_CAPACITY"), AppDomain: domain,
			AccessMode: mode, Port: port, PDFMaxBytes: pdfMaxBytes, PDFWorkspaceQuotaBytes: pdfQuotaBytes,
		},
		GatewayTiming: gatewayTiming, ConnectionLimit: connectionLimit, Retention: retention,
		AlertAllocationThreshold: alertAllocationThreshold, AlertCapacityPercent: alertCapacityPercent, AlertWebhook: alertWebhook,
	}
	runnerConfig, runnerContext, readerImage := getenv("BENTO_RETRIEVAL_KUBECONFIG"), getenv("BENTO_RETRIEVAL_KUBE_CONTEXT"), getenv("BENTO_RETRIEVAL_IMAGE")
	if runnerConfig != "" || runnerContext != "" || readerImage != "" {
		if runnerConfig == "" || runnerContext == "" || readerImage == "" || runnerConfig == cfg.Kubernetes.Kubeconfig {
			return Config{}, errors.New("retrieval requires a separate runner kubeconfig, context and reader image")
		}
		cfg.Retrieval = &Retrieval{Kubeconfig: runnerConfig, Context: runnerContext, Image: readerImage}
	}
	if namespace := getenv("BENTO_DESTRUCTION_EVIDENCE_NAMESPACE"); namespace != "" {
		kubeconfig := getenv("BENTO_DESTRUCTION_KUBECONFIG")
		kubeContext := getenv("BENTO_DESTRUCTION_KUBE_CONTEXT")
		if !dnsLabel.MatchString(namespace) || namespace == cfg.Kubernetes.Namespace || kubeconfig == "" || kubeContext == "" {
			return Config{}, errors.New("destruction requires a separate evidence namespace and a deleter kubeconfig/context")
		}
		cfg.Destruction = &Destruction{Namespace: namespace, Kubeconfig: kubeconfig, Context: kubeContext}
	}
	if mode := getenv("BENTO_DESTRUCTION_TWO_OPERATORS"); mode != "" {
		if mode != "true" || cfg.Destruction == nil {
			return Config{}, errors.New("two operators requires true and destruction configuration")
		}
		cfg.Destruction.TwoOperators = true
	}
	if mode := getenv("BENTO_HOSTPATH_PHYSICAL_RECOVERY"); mode != "" {
		if mode != "true" || cfg.Destruction == nil {
			return Config{}, errors.New("hostpath physical recovery requires true and destruction configuration")
		}
		cfg.Destruction.HostPathMeterNamespace = cfg.Destruction.Namespace
	}
	if socket != "" && (cfg.Retrieval != nil || cfg.Destruction != nil) {
		return Config{}, errors.New("Kubernetes retrieval and destruction require the Kubernetes provider")
	}
	return cfg, nil
}

func configuredDuration(getenv func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	raw := getenv(key)
	if raw == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration < time.Second || duration%time.Second != 0 {
		return 0, fmt.Errorf("%s must be a positive whole-second duration", key)
	}
	return duration, nil
}

func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func LoadMembers(path, issuer string) (map[Identity]string, error) {
	var entries []struct{ Issuer, Subject, MemberID string }
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read BENTO_MEMBERS_FILE: %w", err)
	}
	if json.Unmarshal(body, &entries) != nil || len(entries) == 0 {
		return nil, errors.New("BENTO_MEMBERS_FILE must contain a nonempty JSON array of members")
	}
	members, ids := make(map[Identity]string), make(map[string]bool)
	for _, entry := range entries {
		key := Identity{Issuer: entry.Issuer, Subject: entry.Subject}
		if entry.Issuer != issuer || strings.TrimSpace(entry.Subject) == "" || strings.TrimSpace(entry.MemberID) == "" ||
			members[key] != "" || ids[entry.MemberID] {
			return nil, errors.New("BENTO_MEMBERS_FILE requires unique subjects and member IDs for the configured issuer")
		}
		members[key], ids[entry.MemberID] = entry.MemberID, true
	}
	return members, nil
}
