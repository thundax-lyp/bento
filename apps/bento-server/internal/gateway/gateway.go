package gateway

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

const sessionCookie = "__Host-bento-env"
const entryPath = "/_bento/entry"

type Identity struct{ MemberID, SessionID string }

// Binding identifies the current ready environment and its trusted DSH endpoint.
type Binding struct{ Host, InstanceID, Version, BackendURL, LaunchToken string }

type Timing = config.GatewayTiming

type Gateway struct {
	Audit           *slog.Logger
	Timeouts        config.Timing
	Timing          Timing
	PortalOrigin    string
	Identity        func(*http.Request) (Identity, bool)
	Active          func(context.Context, Identity) bool
	Ready           func(ctx context.Context, memberID, workspaceID string) (Binding, bool)
	BindingStatus   func(ctx context.Context, memberID, workspaceID string) (binding Binding, ready, unavailable bool)
	ObserveUpstream func(context.Context, string, string, bool, time.Time)
	Transport       http.RoundTripper
	Quota           *ConnectionQuota
	Store           grantStore
	connections     sync.Map
}

type connection struct {
	user      Identity
	workspace string
	cancel    context.CancelFunc
}

// CloseSession terminates active proxy requests, including upgraded connections.
// The portal must invalidate the login session before calling CloseSession.
func (g *Gateway) CloseSession(user Identity) {
	g.closeConnections(func(conn *connection) bool { return conn.user == user })
}

// CloseWorkspace terminates active requests after the Workspace becomes closing.
func (g *Gateway) CloseWorkspace(id string) {
	g.closeConnections(func(conn *connection) bool { return conn.workspace == id })
}

// CloseMember cancels the member's requests across all login sessions.
func (g *Gateway) CloseMember(id string) {
	g.closeConnections(func(conn *connection) bool { return conn.user.MemberID == id })
}

func (g *Gateway) closeConnections(matches func(*connection) bool) {
	g.connections.Range(func(key, _ any) bool {
		conn := key.(*connection)
		if matches(conn) {
			conn.cancel()
		}
		return true
	})
}

func (g *Gateway) lookup(ctx context.Context, member, id string) (Binding, bool, bool) {
	if g.BindingStatus != nil {
		return g.BindingStatus(ctx, member, id)
	}
	binding, ready := g.Ready(ctx, member, id)
	return binding, ready, false
}

func (g *Gateway) current(r *http.Request, value grant) (Binding, bool, bool) {
	if !time.Now().Before(value.expires) {
		return Binding{}, false, false
	}
	binding, ready, unavailable := g.lookup(r.Context(), value.user.MemberID, value.workspace)
	matches := ready && bytes.Equal(bindingHash(binding), value.binding)
	if (matches || unavailable) && g.Active(r.Context(), value.user) {
		return binding, matches, unavailable
	}
	return Binding{}, false, false
}

func backendURL(binding Binding) (*url.URL, bool) {
	backend, err := url.Parse(binding.BackendURL)
	return backend, err == nil && backend.Host != "" && backend.User == nil &&
		(backend.Path == "" || backend.Path == "/") && backend.RawQuery == "" &&
		(backend.Scheme == "http" || backend.Scheme == "https")
}

// Access serves POST /api/v1/workspaces/{workspaceId}/access on the portal.
func (g *Gateway) Access(w http.ResponseWriter, r *http.Request) {
	audit := beginAudit(w, g.Audit, "access")
	user, ok := g.Identity(r)
	if !ok || !g.Active(r.Context(), user) {
		audit.decision("deny", "identity")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if g.PortalOrigin != "https://"+r.Host || r.Header.Get("Origin") != g.PortalOrigin {
		audit.decision("deny", "origin")
		w.WriteHeader(http.StatusForbidden)
		return
	}
	workspace := r.PathValue("workspaceId")
	binding, ok, unavailable := g.lookup(r.Context(), user.MemberID, workspace)
	if unavailable {
		audit.decision("deny", "binding_unavailable")
		writeUpstreamUnavailable(w)
		return
	}
	if !ok || binding.Host == "" || binding.Host == r.Host {
		audit.decision("deny", "binding_missing")
		http.NotFound(w, r)
		return
	}
	if _, ok := backendURL(binding); !ok {
		audit.decision("deny", "backend_invalid")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	ticket, err := g.Store.put(r.Context(), true, binding.Host, grant{user: user, workspace: workspace, binding: bindingHash(binding)}, cmp.Or(g.Timing.TicketTTL, config.DefaultTicketTTL))
	if err != nil {
		audit.decision("deny", "store_unavailable")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	audit.decision("allow", "ticket_issued")
	w.Header().Set("Content-Type", "application/json")
	entry := url.URL{Scheme: "https", Host: binding.Host, Path: entryPath, RawQuery: "ticket=" + ticket}
	json.NewEncoder(w).Encode(map[string]string{"entryUrl": entry.String()})
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	route := "application"
	if r.URL.EscapedPath() == entryPath {
		route = "entry"
	}
	audit := beginAudit(w, g.Audit, route)
	if r.Method == http.MethodConnect || r.URL.IsAbs() || r.URL.Host != "" ||
		!strings.HasPrefix(r.URL.Path, "/") || strings.HasPrefix(r.URL.Path, "//") {
		audit.decision("deny", "request_target")
		http.NotFound(w, r)
		return
	}
	if route == "entry" {
		g.exchange(w, r, audit)
		return
	}
	// Only the ticket exchange is exposed in Bento's reserved namespace.
	for _, route := range []string{r.URL.Path, path.Clean(r.URL.Path)} {
		if route == "/_bento" || strings.HasPrefix(route, "/_bento/") {
			audit.decision("deny", "reserved_route")
			http.NotFound(w, r)
			return
		}
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		audit.decision("deny", "session_missing")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	value, err := g.Store.get(r.Context(), false, r.Host, cookie.Value)
	if errors.Is(err, sql.ErrNoRows) {
		audit.decision("deny", "session_invalid")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if err != nil {
		audit.decision("deny", "store_unavailable")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	origin := r.Header.Get("Origin")
	if (origin != "" && origin != "https://"+r.Host) ||
		(origin == "" && (r.Method != http.MethodGet && r.Method != http.MethodHead || r.Header.Get("Upgrade") != "")) {
		audit.decision("deny", "origin")
		w.WriteHeader(http.StatusForbidden)
		return
	}

	ctx, cancel := context.WithDeadline(r.Context(), value.expires)
	defer cancel()
	conn := &connection{user: value.user, workspace: value.workspace, cancel: cancel}
	g.connections.Store(conn, streamRoute{})
	defer g.connections.Delete(conn)
	// Recheck after registration so concurrent logout either sees this request
	// or invalidates it before it reaches the backend.
	r = r.WithContext(ctx)
	binding, current, unavailable := g.current(r, value)
	if unavailable {
		audit.decision("deny", "binding_unavailable")
		writeUpstreamUnavailable(w)
		return
	}
	if !current {
		audit.decision("deny", "grant_inactive")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	backend, ok := backendURL(binding)
	if !ok {
		audit.decision("deny", "backend_invalid")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	// Publish the verified route before proxying. A periodic check that
	// already took its snapshot will see this route on its next pass.
	g.connections.Store(conn, streamRoute{binding.InstanceID, binding.Version, binding.BackendURL})
	var stream streamReservation
	if g.Quota != nil {
		stream.quota = g.Quota
		defer stream.finish()
		if r.Header.Get("Upgrade") != "" || acceptsEventStream(r.Header.Values("Accept")) {
			if err := stream.reserve(ctx, value.user.MemberID); err != nil {
				audit.decision("deny", "quota")
				writeProxyError(w, r, err)
				return
			}
		}
	}
	at := time.Now()
	// ReverseProxy clears response headers after each informational response.
	// Restore our ID on both paths before the final status is written.
	proxy := httputil.ReverseProxy{Transport: auditedTransport{audit, g.Transport}, ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
		w.Header().Set(requestIDHeader, audit.id)
		if g.ObserveUpstream != nil && !errors.Is(err, errConnectionLimit) && !errors.Is(err, errQuotaUnavailable) && ctx.Err() == nil {
			g.ObserveUpstream(ctx, value.workspace, binding.Version, true, at)
		}
		writeProxyError(w, r, err)
	},
		ModifyResponse: func(res *http.Response) error {
			w.Header().Set(requestIDHeader, audit.id)
			if g.ObserveUpstream != nil {
				g.ObserveUpstream(ctx, value.workspace, binding.Version, upstreamUnavailable(res.StatusCode), at)
			}
			return stream.observe(ctx, value.user.MemberID, res)
		}, Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(backend)
			p.Out.Host = r.Host
			p.Out.Header.Del("Cookie")
			for _, cookie := range r.Cookies() {
				if strings.HasPrefix(cookie.Name, "dsh-auth-") {
					p.Out.AddCookie(cookie)
				}
			}
		}}
	audit.decision("allow", "binding_verified")
	proxy.ServeHTTP(w, r)
}

func upstreamUnavailable(status int) bool {
	return status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func writeUpstreamUnavailable(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "Workspace application temporarily unavailable", http.StatusBadGateway)
}

func (g *Gateway) exchange(w http.ResponseWriter, r *http.Request, audit routeAudit) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	key := r.URL.Query().Get("ticket")
	if r.Method != http.MethodGet || key == "" {
		audit.decision("deny", "entry_request")
		http.NotFound(w, r)
		return
	}
	value, err := g.Store.get(r.Context(), true, r.Host, key)
	if errors.Is(err, sql.ErrNoRows) {
		audit.decision("deny", "ticket_invalid")
		http.NotFound(w, r)
		return
	}
	if err != nil {
		audit.decision("deny", "store_unavailable")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	binding, current, unavailable := g.current(r, value)
	if unavailable {
		audit.decision("deny", "binding_unavailable")
		writeUpstreamUnavailable(w)
		return
	}
	if !current {
		audit.decision("deny", "grant_inactive")
		http.NotFound(w, r)
		return
	}
	backend, ok := backendURL(binding)
	if !ok {
		audit.decision("deny", "backend_invalid")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cmp.Or(g.Timing.ExchangeTimeout, config.DefaultExchangeTimeout))
	defer cancel()
	launch := url.URL{Scheme: backend.Scheme, Host: backend.Host, Path: "/", RawQuery: url.Values{"token": {binding.LaunchToken}}.Encode()}
	req := (&http.Request{Method: http.MethodGet, URL: &launch, Header: make(http.Header)}).WithContext(ctx)
	req.Host = r.Host
	client := http.Client{Transport: auditedTransport{audit, g.Transport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	at := time.Now()
	audit.decision("allow", "binding_verified")
	res, err := client.Do(req)
	if err != nil {
		if g.ObserveUpstream != nil && r.Context().Err() == nil {
			g.ObserveUpstream(ctx, value.workspace, binding.Version, true, at)
		}
		writeUpstreamUnavailable(w)
		return
	}
	defer res.Body.Close()
	if g.ObserveUpstream != nil && upstreamUnavailable(res.StatusCode) {
		g.ObserveUpstream(ctx, value.workspace, binding.Version, true, at)
	}
	for _, cookie := range res.Cookies() {
		if res.StatusCode == http.StatusSeeOther && res.Header.Get("Location") == "./" && strings.HasPrefix(cookie.Name, "dsh-auth-") && cookie.Value != "" {
			if _, current, _ := g.current(req, value); !current {
				break
			}
			key, err := g.Store.put(ctx, false, r.Host, value, cmp.Or(g.Timing.SessionTTL, config.DefaultSessionTTL))
			if err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if g.ObserveUpstream != nil {
				g.ObserveUpstream(ctx, value.workspace, binding.Version, false, at)
			}
			cookie.Domain, cookie.Path, cookie.Secure = "", "/", true
			http.SetCookie(w, cookie)
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: key, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	w.WriteHeader(http.StatusBadGateway)
}
