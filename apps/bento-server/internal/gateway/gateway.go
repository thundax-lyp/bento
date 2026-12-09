package gateway

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

const sessionCookie = "__Host-bento-env"

type Identity struct{ MemberID, SessionID string }

// Binding identifies the current ready environment and its trusted DSH endpoint.
type Binding struct{ Host, InstanceID, Version, BackendURL, LaunchToken string }

type grant struct {
	user      Identity
	workspace string
	binding   Binding
	backend   *url.URL
	expires   time.Time
}

type Gateway struct {
	PortalOrigin      string
	Identity          func(*http.Request) (Identity, bool)
	Active            func(context.Context, Identity) bool
	Ready             func(ctx context.Context, memberID, workspaceID string) (Binding, bool)
	Transport         http.RoundTripper
	tickets, sessions sync.Map
	connections       sync.Map
}

func remember(store *sync.Map, value grant, ttl time.Duration) string {
	key := rand.Text()
	value.expires = time.Now().Add(ttl)
	store.Store(key, value)
	time.AfterFunc(ttl, func() { store.Delete(key) })
	return key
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

func (g *Gateway) current(r *http.Request, value grant) bool {
	if !time.Now().Before(value.expires) {
		return false
	}
	binding, ready := g.Ready(r.Context(), value.user.MemberID, value.workspace)
	return ready && binding == value.binding && g.Active(r.Context(), value.user)
}

// Access serves POST /api/v1/workspaces/{workspaceId}/access on the portal.
func (g *Gateway) Access(w http.ResponseWriter, r *http.Request) {
	user, ok := g.Identity(r)
	if !ok || !g.Active(r.Context(), user) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if g.PortalOrigin != "https://"+r.Host || r.Header.Get("Origin") != g.PortalOrigin {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	workspace := r.PathValue("workspaceId")
	binding, ok := g.Ready(r.Context(), user.MemberID, workspace)
	if !ok || binding.Host == "" || binding.Host == r.Host {
		http.NotFound(w, r)
		return
	}
	backend, err := url.Parse(binding.BackendURL)
	if err != nil || backend.Host == "" || backend.User != nil || (backend.Path != "" && backend.Path != "/") || backend.RawQuery != "" || (backend.Scheme != "http" && backend.Scheme != "https") {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	ticket := remember(&g.tickets, grant{user: user, workspace: workspace, binding: binding, backend: backend}, time.Minute)
	w.Header().Set("Content-Type", "application/json")
	entry := url.URL{Scheme: "https", Host: binding.Host, Path: "/_bento/entry", RawQuery: "ticket=" + ticket}
	json.NewEncoder(w).Encode(map[string]string{"entryUrl": entry.String()})
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/_bento/entry" {
		g.exchange(w, r)
		return
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	raw, ok := g.sessions.Load(cookie.Value)
	if !ok || raw.(grant).binding.Host != r.Host {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	origin := r.Header.Get("Origin")
	if (origin != "" && origin != "https://"+r.Host) ||
		(origin == "" && (r.Method != http.MethodGet && r.Method != http.MethodHead || r.Header.Get("Upgrade") != "")) {
		w.WriteHeader(http.StatusForbidden)
		return
	}

	value := raw.(grant)
	ctx, cancel := context.WithDeadline(r.Context(), value.expires)
	defer cancel()
	conn := &connection{user: value.user, workspace: value.workspace, cancel: cancel}
	g.connections.Store(conn, struct{}{})
	defer g.connections.Delete(conn)
	// Recheck after registration so concurrent logout either sees this request
	// or invalidates it before it reaches the backend.
	r = r.WithContext(ctx)
	if !g.current(r, value) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	proxy := httputil.ReverseProxy{Transport: g.Transport, Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(value.backend)
		p.Out.Host = r.Host
		p.Out.Header.Del("Cookie")
		for _, cookie := range r.Cookies() {
			if strings.HasPrefix(cookie.Name, "dsh-auth-") {
				p.Out.AddCookie(cookie)
			}
		}
	}}
	proxy.ServeHTTP(w, r)
}

func (g *Gateway) exchange(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	key := r.URL.Query().Get("ticket")
	raw, ok := g.tickets.Load(key)
	if r.Method != http.MethodGet || !ok || raw.(grant).binding.Host != r.Host || !g.tickets.CompareAndDelete(key, raw) {
		http.NotFound(w, r)
		return
	}
	value := raw.(grant)
	if !g.current(r, value) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	launch := url.URL{Scheme: value.backend.Scheme, Host: value.backend.Host, Path: "/", RawQuery: url.Values{"token": {value.binding.LaunchToken}}.Encode()}
	req := (&http.Request{Method: http.MethodGet, URL: &launch, Header: make(http.Header)}).WithContext(ctx)
	req.Host = r.Host
	client := http.Client{Transport: g.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	for _, cookie := range res.Cookies() {
		if res.StatusCode == http.StatusSeeOther && res.Header.Get("Location") == "./" && strings.HasPrefix(cookie.Name, "dsh-auth-") && cookie.Value != "" && g.current(r, value) {
			cookie.Domain, cookie.Path, cookie.Secure = "", "/", true
			http.SetCookie(w, cookie)
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: remember(&g.sessions, value, 8*time.Hour), Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	w.WriteHeader(http.StatusBadGateway)
}
