package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"time"

	_ "github.com/lib/pq"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/gateway"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/web"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("kubectl"); err != nil {
		return errors.New("kubectl must be available on PATH")
	}
	kubeconfig, err := os.Stat(cfg.kubernetes.Kubeconfig)
	if err != nil || !kubeconfig.Mode().IsRegular() {
		return errors.New("BENTO_KUBECONFIG must name a readable kubeconfig file")
	}

	db, err := sql.Open("postgres", cfg.databaseURL)
	if err != nil {
		return errors.New("invalid BENTO_DATABASE_URL")
	}
	defer db.Close()

	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	ctx, cancel := context.WithTimeout(workerCtx, 20*time.Second)
	defer cancel()
	if cfg.retriever != nil {
		if err := cfg.retriever.VerifyRunnerIdentity(ctx); err != nil {
			return err
		}
	}
	spaces := workspace.Service{DB: db, Provider: cfg.kubernetes, Template: cfg.kubernetes.Template, Destroyer: cfg.destroyer}
	cancel()
	handler, err := serverHandler(workerCtx, cfg, &spaces)
	if err != nil {
		return err
	}
	go (gateway.PostgresStore{DB: db}).RunCleanup(workerCtx, func(err error) { log.Printf("clean up expired Gateway grants: %v", err) })
	go spaces.RunCloseOperations(workerCtx)
	go spaces.RunReopenOperations(workerCtx)
	go spaces.RunRetrievalOperations(workerCtx)
	go spaces.RunDestructionOperations(workerCtx)

	server := http.Server{
		Addr: cfg.listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 60 * time.Second,
	}
	log.Printf("Bento listening on %s", cfg.listen)
	return server.ListenAndServe()
}

func initSchema(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(385087427)"); err != nil {
		return err
	}
	for _, schema := range []string{auth.Schema, workspace.Schema, gateway.Schema} {
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func serverHandler(lifecycle context.Context, cfg config, spaces *workspace.Service) (http.Handler, error) {
	ctx, cancel := context.WithTimeout(lifecycle, 20*time.Second)
	defer cancel()
	if err := initSchema(ctx, spaces.DB); err != nil {
		return nil, errors.New("initialize Bento PostgreSQL schema")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // Sandbox targets are reached directly over the private network.
	proxy := &gateway.Gateway{PortalOrigin: cfg.origin, Transport: transport, Store: gateway.PostgresStore{DB: spaces.DB}}
	if cfg.connectionLimit > 0 {
		proxy.Quota = gateway.NewConnectionQuota(spaces.DB, cfg.connectionLimit, log.Printf)
		log.Printf("Gateway connection quota owner %s, member limit %d", proxy.Quota.OwnerID(), cfg.connectionLimit)
	}
	identity, err := auth.New(ctx, cfg.issuer, cfg.clientID, cfg.clientSecret, cfg.origin, cfg.members, spaces.DB, func(s auth.Session) {
		proxy.CloseSession(gateway.Identity(s))
	})
	if err != nil {
		return nil, fmt.Errorf("initialize OIDC: %w", err)
	}
	if err := auth.SeedOperators(ctx, spaces.DB, cfg.operators); err != nil {
		return nil, fmt.Errorf("initialize legacy Bento operators: %w", err)
	}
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
	proxy.Ready = func(ctx context.Context, member, id string) (gateway.Binding, bool) {
		host := id + "." + cfg.kubernetes.AppDomain
		if !environmentHost(host, cfg.kubernetes.AppDomain) {
			return gateway.Binding{}, false
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		binding, ok := spaces.Ready(ctx, member, id)
		if !ok || binding.AppURL != "https://"+host {
			return gateway.Binding{}, false
		}
		return gateway.Binding{Host: host, InstanceID: binding.Instance, Version: binding.Version,
			BackendURL: binding.Target, LaunchToken: binding.LaunchToken}, true
	}
	portal := http.NewServeMux()
	identity.Register(portal)
	web.RegisterPortal(portal, identity, roles, spaces.AllocationEnabled)
	spaces.CloseWorkspace = proxy.CloseWorkspace
	spaces.CloseMember, spaces.ExitSession = proxy.CloseMember, identity.FromRequest
	spaces.KnownMember, spaces.SharedRoles, spaces.Retention = identity.KnowsMember, true, cfg.retention
	if spaces.VerifyRetained == nil {
		spaces.VerifyRetained = cfg.kubernetes.VerifyRetainedVolume
	}
	if cfg.retriever != nil {
		spaces.Retrier = cfg.retriever
	}
	identity.RegisterAdmission(portal, roles, spaces.RequireOperator, spaces.RestoreMember)
	spaces.Register(portal, identity.ReadSession)
	portal.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", proxy.Access)
	go proxy.RunConnectionChecks(lifecycle, spaces.DB, func(err error) {
		log.Printf("recheck Gateway connections: %v", err)
	})
	return hostRouter(cfg.portalHost, cfg.kubernetes.AppDomain, portal, proxy), nil
}

func hostRouter(portalHost, domain string, portal, proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == portalHost:
			portal.ServeHTTP(w, r)
		case environmentHost(r.Host, domain):
			proxy.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}
