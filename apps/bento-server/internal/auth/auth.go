package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	loginCookie         = "__Host-bento-login"
	sessionCookie       = "__Host-bento-session"
	loginTTL            = 5 * time.Minute
	sessionTTL          = 8 * time.Hour
	identityUnavailable = "Identity service unavailable. Start a new login and try again."
	identityTimeout     = 10 * time.Second
)

type Identity struct{ Issuer, Subject string }
type Session struct{ MemberID, SessionID string }

type loginAttempt struct {
	nonce, verifier string
	expires         time.Time
}

type Auth struct {
	oauth     oauth2.Config
	verify    func(context.Context, string) (*oidc.IDToken, error)
	origin    string
	issuer    string
	members   map[Identity]string
	mu        sync.Mutex
	attempts  map[string]loginAttempt
	db        *sql.DB
	onRevoked func(Session)
}

// New discovers the configured issuer. origin is the public HTTPS origin,
// without a trailing slash. members contains only preapproved identities.
// onRevoked runs synchronously after PostgreSQL confirms revocation. Wire it to
// the Gateway's CloseSession on the same replica.
func New(ctx context.Context, issuer, clientID, secret, origin string, members map[Identity]string, db *sql.DB, onRevoked func(Session)) (*Auth, error) {
	public, err := url.Parse(origin)
	if err != nil || public.Host == "" || origin != "https://"+public.Host || db == nil || clientID == "" {
		return nil, errors.New("auth requires an HTTPS portal origin, a database and an OIDC client ID")
	}
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err
	}
	verify, err := newTokenVerifier(ctx, provider, issuer, clientID)
	if err != nil {
		return nil, err
	}
	if err := bindDirectory(ctx, db, members); err != nil {
		return nil, err
	}
	return &Auth{
		oauth:  oauth2.Config{ClientID: clientID, ClientSecret: secret, Endpoint: provider.Endpoint(), RedirectURL: origin + "/auth/callback", Scopes: []string{oidc.ScopeOpenID}},
		verify: verify,
		origin: origin, issuer: issuer, members: maps.Clone(members),
		attempts: make(map[string]loginAttempt), db: db, onRevoked: onRevoked,
	}, nil
}

func (a *Auth) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /login", a.login)
	mux.HandleFunc("GET /auth/callback", a.callback)
	mux.HandleFunc("POST /logout", a.logout)
}

func setCookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}

func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	state := rand.Text()
	attempt := loginAttempt{rand.Text(), oauth2.GenerateVerifier(), now.Add(loginTTL)}
	a.mu.Lock()
	maps.DeleteFunc(a.attempts, func(_ string, v loginAttempt) bool { return !now.Before(v.expires) })
	a.attempts[state] = attempt
	a.mu.Unlock()
	setCookie(w, loginCookie, state, int(loginTTL.Seconds()))
	http.Redirect(w, r, a.oauth.AuthCodeURL(state, oidc.Nonce(attempt.nonce), oauth2.S256ChallengeOption(attempt.verifier)), http.StatusSeeOther)
}

func (a *Auth) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cookie, err := r.Cookie(loginCookie)
	query := r.URL.Query()
	state := query.Get("state")
	if err != nil || state == "" || cookie.Value != state {
		http.Error(w, "Invalid login callback", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	attempt := a.attempts[state]
	delete(a.attempts, state)
	a.mu.Unlock()
	setCookie(w, loginCookie, "", -1)
	if !time.Now().Before(attempt.expires) {
		http.Error(w, "Invalid login state", http.StatusBadRequest)
		return
	}
	if upstream := query.Get("error"); upstream != "" {
		switch upstream {
		case "server_error", "temporarily_unavailable":
			http.Error(w, identityUnavailable, http.StatusServiceUnavailable)
		default:
			http.Error(w, "Login was not completed. Start a new login.", http.StatusUnauthorized)
		}
		return
	}
	code := query.Get("code")
	if code == "" {
		http.Error(w, "Invalid login callback", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), identityTimeout)
	defer cancel()
	token, err := a.oauth.Exchange(ctx, code, oauth2.VerifierOption(attempt.verifier))
	if err != nil {
		var rejected *oauth2.RetrieveError
		if errors.As(err, &rejected) && rejected.ErrorCode == "invalid_grant" &&
			(rejected.Response.StatusCode == http.StatusBadRequest || rejected.Response.StatusCode == http.StatusUnauthorized) {
			http.Error(w, "Authorization code is invalid or expired. Start a new login.", http.StatusUnauthorized)
			return
		}
		http.Error(w, identityUnavailable, http.StatusServiceUnavailable)
		return
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := a.verify(ctx, raw)
	if errors.Is(err, errIdentityKeysUnavailable) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		http.Error(w, identityUnavailable, http.StatusServiceUnavailable)
		return
	}
	if err != nil || id.Issuer != a.issuer || id.Subject == "" || id.Nonce != attempt.nonce {
		http.Error(w, "Invalid identity token", http.StatusUnauthorized)
		return
	}
	identity := Identity{id.Issuer, id.Subject}
	member, directoryOnly, err := lookupMemberBinding(ctx, a.db, identity)
	if err != nil {
		http.Error(w, "Member lookup unavailable", http.StatusServiceUnavailable)
		return
	}
	if member == "" || (directoryOnly && a.members[identity] != member) {
		http.Error(w, "Member access required", http.StatusForbidden)
		return
	}
	sessionToken := rand.Text()
	if err := a.replaceSession(r.Context(), cookieSessionID(r), Session{member, sessionID(sessionToken)}); err != nil {
		if errors.Is(err, ErrMemberRevoked) {
			http.Error(w, "Member access required", http.StatusForbidden)
			return
		}
		http.Error(w, "Session unavailable", http.StatusServiceUnavailable)
		return
	}
	setCookie(w, sessionCookie, sessionToken, int(sessionTTL.Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != a.origin {
		http.Error(w, "Invalid request origin", http.StatusForbidden)
		return
	}
	if err := a.replaceSession(r.Context(), cookieSessionID(r), Session{}); err != nil {
		http.Error(w, "Session unavailable", http.StatusServiceUnavailable)
		return
	}
	setCookie(w, sessionCookie, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
