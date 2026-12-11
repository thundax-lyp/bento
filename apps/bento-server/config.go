package main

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

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

type config struct {
	listen, databaseURL, origin, portalHost string
	issuer, clientID, clientSecret          string
	members                                 map[auth.Identity]string
	operators                               map[string]bool
	retention                               time.Duration
	connectionLimit                         int
	kubernetes                              environment.Kubernetes
	retriever                               *environment.KubernetesRetrier
	destroyer                               environment.DestructionProvider
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func environmentHost(host, domain string) bool {
	label, ok := strings.CutSuffix(host, "."+domain)
	return ok && dnsLabel.MatchString(label)
}

func loadConfig(getenv func(string) string) (config, error) {
	required := strings.Fields(`BENTO_DATABASE_URL BENTO_PORTAL_ORIGIN BENTO_OIDC_ISSUER
		BENTO_OIDC_CLIENT_ID BENTO_OIDC_CLIENT_SECRET BENTO_MEMBERS_FILE BENTO_ENV_DOMAIN
		BENTO_KUBECONFIG BENTO_KUBE_CONTEXT BENTO_KUBE_NAMESPACE BENTO_SANDBOX_TEMPLATE
		BENTO_DSH_IMAGE BENTO_STORAGE_CLASS BENTO_WORKSPACE_CAPACITY`)
	for _, key := range required {
		if strings.TrimSpace(getenv(key)) == "" {
			return config{}, fmt.Errorf("%s is required", key)
		}
	}
	origin, domain := getenv("BENTO_PORTAL_ORIGIN"), getenv("BENTO_ENV_DOMAIN")
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || origin != "https://"+u.Host || strings.ToLower(u.Host) != u.Host {
		return config{}, errors.New("BENTO_PORTAL_ORIGIN must be a lowercase HTTPS origin without a trailing slash")
	}
	if len(domain) > 189 || !strings.Contains(domain, ".") || environmentHost(u.Hostname(), domain) || u.Hostname() == domain {
		return config{}, errors.New("BENTO_ENV_DOMAIN must be a separate DNS suffix for Workspace hosts")
	}
	for _, label := range strings.Split(domain, ".") {
		if !dnsLabel.MatchString(label) {
			return config{}, errors.New("BENTO_ENV_DOMAIN contains an invalid DNS label")
		}
	}
	issuer := getenv("BENTO_OIDC_ISSUER")
	idp, err := url.Parse(issuer)
	if err != nil || idp.Hostname() == "" || idp.User != nil || idp.RawQuery != "" || idp.Fragment != "" ||
		(idp.Scheme != "https" && (idp.Scheme != "http" || !loopback(idp.Hostname()))) {
		return config{}, errors.New("BENTO_OIDC_ISSUER must use HTTPS or a loopback HTTP development address")
	}
	listen := getenv("BENTO_LISTEN_ADDR")
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	if _, _, err := net.SplitHostPort(listen); err != nil {
		return config{}, errors.New("BENTO_LISTEN_ADDR must be a host:port address")
	}
	port := 3000
	if raw := getenv("BENTO_DSH_PORT"); raw != "" {
		port, err = strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return config{}, errors.New("BENTO_DSH_PORT must be between 1 and 65535")
		}
	}
	connectionLimit := 6
	if raw := getenv("BENTO_MEMBER_CONNECTION_LIMIT"); raw != "" {
		connectionLimit, err = strconv.Atoi(raw)
		if err != nil || connectionLimit < 1 {
			return config{}, errors.New("BENTO_MEMBER_CONNECTION_LIMIT must be a positive integer")
		}
	}
	mode := getenv("BENTO_WORKSPACE_ACCESS_MODE")
	if mode != "" && mode != "ReadWriteOncePod" && mode != "ReadWriteOnce" {
		return config{}, errors.New("BENTO_WORKSPACE_ACCESS_MODE must be ReadWriteOncePod or ReadWriteOnce")
	}
	members, err := loadMembers(getenv("BENTO_MEMBERS_FILE"), issuer)
	if err != nil {
		return config{}, err
	}
	retention := 30 * 24 * time.Hour
	if raw := getenv("BENTO_WORKSPACE_RETENTION"); raw != "" {
		retention, err = time.ParseDuration(raw)
		if err != nil || retention < time.Second || retention%time.Second != 0 {
			return config{}, errors.New("BENTO_WORKSPACE_RETENTION must be a positive whole-second duration")
		}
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
			return config{}, errors.New("BENTO_OPERATOR_MEMBER_IDS must identify preapproved members")
		}
		operators[id] = true
	}
	fenceNamespace := getenv("BENTO_FENCE_EVIDENCE_NAMESPACE")
	if fenceNamespace != "" && !dnsLabel.MatchString(fenceNamespace) {
		return config{}, errors.New("BENTO_FENCE_EVIDENCE_NAMESPACE must be a Kubernetes namespace")
	}
	cfg := config{
		listen: listen, databaseURL: getenv("BENTO_DATABASE_URL"), origin: origin, portalHost: u.Host,
		issuer: issuer, clientID: getenv("BENTO_OIDC_CLIENT_ID"), clientSecret: getenv("BENTO_OIDC_CLIENT_SECRET"), members: members,
		operators: operators, retention: retention, connectionLimit: connectionLimit,
		kubernetes: environment.Kubernetes{
			Kubeconfig: getenv("BENTO_KUBECONFIG"), Context: getenv("BENTO_KUBE_CONTEXT"), Namespace: getenv("BENTO_KUBE_NAMESPACE"),
			Template: getenv("BENTO_SANDBOX_TEMPLATE"), Image: getenv("BENTO_DSH_IMAGE"), RuntimeClass: getenv("BENTO_RUNTIME_CLASS"),
			StorageClass: getenv("BENTO_STORAGE_CLASS"), Capacity: getenv("BENTO_WORKSPACE_CAPACITY"), AppDomain: domain,
			AccessMode: mode, Port: port,
		},
	}
	cfg.kubernetes.ProbeFence = cfg.kubernetes.ConfigMapFenceProbe(fenceNamespace)
	runnerConfig, runnerContext, readerImage := getenv("BENTO_RETRIEVAL_KUBECONFIG"), getenv("BENTO_RETRIEVAL_KUBE_CONTEXT"), getenv("BENTO_RETRIEVAL_IMAGE")
	if runnerConfig != "" || runnerContext != "" || readerImage != "" {
		if runnerConfig == "" || runnerContext == "" || readerImage == "" || runnerConfig == cfg.kubernetes.Kubeconfig {
			return config{}, errors.New("retrieval requires a separate runner kubeconfig, context and reader image")
		}
		cfg.retriever = &environment.KubernetesRetrier{
			Provider: cfg.kubernetes, Image: readerImage,
			Runner: environment.Kubernetes{Kubeconfig: runnerConfig, Context: runnerContext, Namespace: cfg.kubernetes.Namespace},
		}
	}
	if namespace := getenv("BENTO_DESTRUCTION_EVIDENCE_NAMESPACE"); namespace != "" {
		kubeconfig := getenv("BENTO_DESTRUCTION_KUBECONFIG")
		kubeContext := getenv("BENTO_DESTRUCTION_KUBE_CONTEXT")
		if !dnsLabel.MatchString(namespace) || namespace == cfg.kubernetes.Namespace || kubeconfig == "" || kubeContext == "" {
			return config{}, errors.New("destruction requires a separate evidence namespace and a deleter kubeconfig/context")
		}
		deleter := cfg.kubernetes
		deleter.Kubeconfig, deleter.Context = kubeconfig, kubeContext
		cfg.destroyer = environment.KubernetesDestroyer{
			Provider: cfg.kubernetes, Deleter: deleter,
			Probe: cfg.kubernetes.ConfigMapDestructionProbe(namespace),
		}
	}
	return cfg, nil
}

func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func loadMembers(path, issuer string) (map[auth.Identity]string, error) {
	var entries []struct{ Issuer, Subject, MemberID string }
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read BENTO_MEMBERS_FILE: %w", err)
	}
	if json.Unmarshal(body, &entries) != nil || len(entries) == 0 {
		return nil, errors.New("BENTO_MEMBERS_FILE must contain a nonempty JSON array of members")
	}
	members, ids := make(map[auth.Identity]string), make(map[string]bool)
	for _, entry := range entries {
		key := auth.Identity{Issuer: entry.Issuer, Subject: entry.Subject}
		if entry.Issuer != issuer || strings.TrimSpace(entry.Subject) == "" || strings.TrimSpace(entry.MemberID) == "" ||
			members[key] != "" || ids[entry.MemberID] {
			return nil, errors.New("BENTO_MEMBERS_FILE requires unique subjects and member IDs for the configured issuer")
		}
		members[key], ids[entry.MemberID] = entry.MemberID, true
	}
	return members, nil
}
