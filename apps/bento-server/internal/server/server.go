package server

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/lib/pq"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/gateway"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/operations"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/web"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

func Run() error {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err
	}
	if cfg.LocalProviderSocket == "" {
		if _, err := exec.LookPath("kubectl"); err != nil {
			return errors.New("kubectl must be available on PATH")
		}
		kubeconfig, err := os.Stat(cfg.Kubernetes.Kubeconfig)
		if err != nil || !kubeconfig.Mode().IsRegular() {
			return errors.New("BENTO_KUBECONFIG must name a readable kubeconfig file")
		}
	} else {
		info, err := os.Stat(cfg.LocalProviderSocket)
		if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0o077 != 0 {
			return errors.New("BENTO_LOCAL_PROVIDER_SOCKET must name an owner-only Unix socket")
		}
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		return errors.New("invalid BENTO_DATABASE_URL")
	}
	defer db.Close()

	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	ctx, cancel := context.WithTimeout(workerCtx, cfg.Timeouts.Get(config.Startup))
	defer cancel()
	spaces := workspace.Service{DB: db, Template: cfg.Kubernetes.Template}
	if cfg.LocalProviderSocket != "" {
		spaces.Provider = environment.NewLocalBridge(cfg.LocalProviderSocket)
	} else {
		provider := kubernetesProvider(cfg)
		spaces.Provider = provider
		retriever := kubernetesRetriever(cfg, provider)
		if retriever != nil {
			if err := retriever.VerifyRunnerIdentity(ctx); err != nil {
				return err
			}
		}
		if cfg.Destruction != nil {
			spaces.TwoOperators = cfg.Destruction.TwoOperators
			deleter := provider
			deleter.Kubeconfig, deleter.Context = cfg.Destruction.Kubeconfig, cfg.Destruction.Context
			spaces.Destroyer = environment.KubernetesDestroyer{
				HostPathMeterNamespace: cfg.Destruction.HostPathMeterNamespace, Provider: provider, Deleter: deleter, Probe: provider.ConfigMapDestructionProbe(cfg.Destruction.Namespace),
			}
		}
	}
	cancel()
	handler, err := serverHandler(workerCtx, cfg, &spaces)
	if err != nil {
		return err
	}
	go (gateway.PostgresStore{DB: db, Timeouts: cfg.Timeouts}).RunCleanup(workerCtx, func(err error) { log.Printf("clean up expired Gateway grants: %v", err) })
	go spaces.RunCloseOperations(workerCtx)
	go spaces.RunReopenOperations(workerCtx)
	go spaces.RunRetrievalOperations(workerCtx)
	go spaces.RunDestructionOperations(workerCtx)
	go spaces.RunConfirmationCases(workerCtx)

	server := http.Server{
		Addr: cfg.Listen, Handler: handler, ReadHeaderTimeout: cfg.Timeouts.Get(config.HTTPReadHeader),
		IdleTimeout: cfg.Timeouts.Get(config.HTTPIdle),
	}
	log.Printf("Bento listening on %s", cfg.Listen)
	shutdown, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	return serveUntilShutdown(shutdown, &server, listener)
}

// Shutdown doesn't track hijacked WebSockets. Keep the database open until
// their proxy handlers have closed the upstream and released their own slots.
// A timeout deliberately leaves unconfirmed slots for operator reconciliation.
func serveUntilShutdown(shutdown context.Context, server *http.Server, listener net.Listener) error {
	requests, cancel := context.WithCancel(context.Background())
	defer cancel()
	server.BaseContext = func(net.Listener) context.Context { return requests }
	var handlers sync.WaitGroup
	handler := server.Handler
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlers.Add(1)
		defer handlers.Done()
		handler.ServeHTTP(w, r)
	})
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()
	select {
	case err := <-stopped:
		return err
	case <-shutdown.Done():
	}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	server.RegisterOnShutdown(cancel)
	if err := server.Shutdown(ctx); err != nil {
		return err
	}
	// At this point the listener and ordinary HTTP connections are closed.
	// Every hijacked connection already entered the handler above.
	done := make(chan struct{})
	go func() { handlers.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return nil
	}
}

func initSchema(ctx context.Context, db *sql.DB) error {
	// The advisory lock serializes migrations but not traffic from old replicas.
	// Roll back the entire migration before retrying transient lock contention.
	for {
		err := initSchemaOnce(ctx, db)
		var pg *pq.Error
		if !errors.As(err, &pg) || (pg.Code != "55P03" && pg.Code != "40P01") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func initSchemaOnce(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(385087427)"); err != nil {
		return err
	}
	// Avoid holding a chain of DDL locks while waiting on a busy table.
	if _, err := tx.ExecContext(ctx, "SET LOCAL lock_timeout = '100ms'"); err != nil {
		return err
	}
	for _, schema := range []string{auth.Schema, workspace.Schema, gateway.Schema, operations.Schema} {
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func serverHandler(lifecycle context.Context, cfg config.Config, spaces *workspace.Service) (http.Handler, error) {
	var transport http.RoundTripper = sandboxTransport(cfg.Timeouts)
	if cfg.LocalProviderSocket != "" {
		transport = environment.EmbedTransport{Transport: transport, Port: cfg.Kubernetes.Port, ProxyPort: cfg.LocalEmbedProxyPort}
	}
	return serverHandlerWithSandboxTransport(lifecycle, cfg, spaces, transport)
}

func sandboxTransport(timeouts config.Timing) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: timeouts.Get(config.GatewayDial), KeepAlive: timeouts.Get(config.GatewayKeepAlive)}).DialContext
	transport.IdleConnTimeout = timeouts.Get(config.GatewayIdleConnection)
	transport.TLSHandshakeTimeout = timeouts.Get(config.GatewayTLS)
	transport.ResponseHeaderTimeout = timeouts.Get(config.GatewayHeaders)
	transport.Proxy = nil // Sandbox targets are reached directly over the private network.
	return transport
}

func serverHandlerWithSandboxTransport(lifecycle context.Context, cfg config.Config, spaces *workspace.Service, transport http.RoundTripper) (http.Handler, error) {
	ctx, cancel := context.WithTimeout(lifecycle, cfg.Timeouts.Get(config.Startup))
	defer cancel()
	if err := initSchema(ctx, spaces.DB); err != nil {
		return nil, errors.New("initialize Bento PostgreSQL schema")
	}
	proxy := &gateway.Gateway{Timing: cfg.GatewayTiming, Timeouts: cfg.Timeouts, PortalOrigin: cfg.Origin, Transport: transport, Store: gateway.PostgresStore{DB: spaces.DB, Timeouts: cfg.Timeouts}}
	if cfg.ConnectionLimit > 0 {
		proxy.Quota = gateway.NewConnectionQuota(spaces.DB, cfg.ConnectionLimit, log.Printf)
		proxy.Quota.Timeouts = cfg.Timeouts
		log.Printf("Gateway connection quota owner %s, member limit %d", proxy.Quota.OwnerID(), cfg.ConnectionLimit)
	}
	identity, err := auth.New(ctx, cfg.Issuer, cfg.ClientID, cfg.ClientSecret, cfg.Origin, cfg.Members, spaces.DB, func(s auth.Session) {
		proxy.CloseSession(gateway.Identity(s))
	}, cfg.Timeouts)
	if err != nil {
		return nil, fmt.Errorf("initialize OIDC: %w", err)
	}
	if err := auth.SeedOperators(ctx, spaces.DB, cfg.Operators); err != nil {
		return nil, fmt.Errorf("initialize legacy Bento operators: %w", err)
	}
	spaces.Timeouts = cfg.Timeouts
	roles := func(ctx context.Context, member string) (auth.Role, error) {
		return auth.ReadRole(ctx, spaces.DB, member)
	}
	proxy.Identity = func(r *http.Request) (gateway.Identity, bool) {
		s, ok := identity.FromRequest(r)
		return gateway.Identity(s), ok
	}
	proxy.Active = func(ctx context.Context, user gateway.Identity) bool {
		s, ok := identity.LookupSession(ctx, user.SessionID)
		return ok && gateway.Identity(s) == user
	}
	proxy.BindingStatus = func(ctx context.Context, member, id string) (gateway.Binding, bool, bool) {
		host := id + "." + cfg.Kubernetes.AppDomain
		if !config.EnvironmentHost(host, cfg.Kubernetes.AppDomain) {
			return gateway.Binding{}, false, false
		}
		ctx, cancel := context.WithTimeout(ctx, cfg.Timeouts.Get(config.GatewayBinding))
		defer cancel()
		binding, ok, unavailable := spaces.BindingStatus(ctx, member, id)
		if !ok || binding.AppURL != "https://"+host {
			return gateway.Binding{}, false, unavailable
		}
		return gateway.Binding{Host: host, InstanceID: binding.Instance, Version: binding.Version,
			BackendURL: binding.Target, LaunchToken: binding.LaunchToken}, true, false
	}
	portal := http.NewServeMux()
	identity.Register(portal)
	monitor := operations.Monitor{DB: spaces.DB, ConnectionLimit: cfg.ConnectionLimit, AllocationThreshold: cmp.Or(cfg.AlertAllocationThreshold, 3), CapacityPercent: cmp.Or(cfg.AlertCapacityPercent, 80), Webhook: cfg.AlertWebhook}
	monitor.Register(portal, identity.ReadSession)
	spaces.ObserveStorage = func(ctx context.Context, workspaceID, version string, failing bool, at time.Time) {
		monitor.Observe(ctx, "storage_unavailable", workspaceID, version, failing, at)
	}
	proxy.ObserveUpstream = func(ctx context.Context, workspaceID, version string, failing bool, at time.Time) {
		monitor.Observe(ctx, "proxy_unavailable", workspaceID, version, failing, at)
	}
	go monitor.Run(lifecycle, cfg.Timeouts.Get(config.OperationInterval))
	go monitor.RunDelivery(lifecycle)

	web.RegisterPortal(portal, identity, roles, spaces.AllocationEnabled)
	spaces.CloseWorkspace = proxy.CloseWorkspace
	spaces.CloseMember, spaces.ExitSession = proxy.CloseMember, identity.FromRequest
	spaces.KnownMember, spaces.SharedRoles, spaces.Retention = identity.KnowsMember, true, cfg.Retention
	if cfg.LocalProviderSocket == "" && (spaces.VerifyRetained == nil || cfg.Retrieval != nil) {
		provider := kubernetesProvider(cfg)
		if spaces.VerifyRetained == nil {
			spaces.VerifyRetained = provider.VerifyRetainedVolume
		}
		if cfg.Retrieval != nil {
			spaces.Retrier = kubernetesRetriever(cfg, provider)
		}
	}
	identity.RegisterAdmission(portal, roles, spaces.RequireOperator, spaces.RestoreMember)
	spaces.Register(portal, identity.ReadSession)
	portal.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", proxy.Access)
	go proxy.RunConnectionChecks(lifecycle, spaces.DB, func(err error) {
		log.Printf("recheck Gateway connections: %v", err)
	})
	return hostRouter(cfg.PortalHost, cfg.Kubernetes.AppDomain, portal, proxy), nil
}

func hostRouter(portalHost, domain string, portal, proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == portalHost:
			portal.ServeHTTP(w, r)
		case config.EnvironmentHost(r.Host, domain):
			proxy.ServeHTTP(w, r)
		default:
			gateway.RejectHost(w, r)
		}
	})
}

func kubernetesProvider(cfg config.Config) environment.Kubernetes {
	k := cfg.Kubernetes
	provider := environment.Kubernetes{
		Timeouts:   cfg.Timeouts,
		Kubeconfig: k.Kubeconfig, Context: k.Context, Namespace: k.Namespace,
		Template: k.Template, Image: k.Image, RuntimeClass: k.RuntimeClass,
		StorageClass: k.StorageClass, Capacity: k.Capacity, AppDomain: k.AppDomain,
		AccessMode: k.AccessMode, Port: k.Port,
	}
	provider.WatchHostPathFence = cfg.Destruction != nil && cfg.Destruction.HostPathMeterNamespace != ""
	provider.ReplacementNamespace = k.RBDProofNamespace
	provider.ProbeFence = provider.ConfigMapFenceProbe(k.FenceNamespace)
	provider.ShareConcurrentInspections()
	return provider
}

func kubernetesRetriever(cfg config.Config, provider environment.Kubernetes) *environment.KubernetesRetrier {
	if cfg.Retrieval == nil {
		return nil
	}
	return &environment.KubernetesRetrier{
		Provider: provider, Image: cfg.Retrieval.Image,
		Runner: environment.Kubernetes{
			Timeouts: cfg.Timeouts, Kubeconfig: cfg.Retrieval.Kubeconfig,
			Context: cfg.Retrieval.Context, Namespace: provider.Namespace,
		},
	}
}
