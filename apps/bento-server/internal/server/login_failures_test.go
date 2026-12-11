package server

import (
	"database/sql"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

const (
	loginAttemptCookie = "__Host-bento-login"
	bentoSessionCookie = "__Host-bento-session"
)

func TestPortalLoginFailures(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db := isolationDatabase(t, dsn)
	var exchanges atomic.Int64
	var disconnect atomic.Bool
	var keysDown atomic.Bool
	var keysTruncated atomic.Bool
	idp, expireCode := admissionIssuerWithFaults(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/keys" && keysDown.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		if r.URL.Path == "/keys" && keysTruncated.Load() {
			w.Header().Set("Content-Length", "120")
			_, _ = io.WriteString(w, `{"keys":[`)
			return true
		}
		if r.URL.Path != "/token" {
			return false
		}
		exchanges.Add(1)
		if !disconnect.Load() {
			return false
		}
		// Close the actual connection before any HTTP response.
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return true
		}
		_ = conn.Close()
		return true
	})
	t.Cleanup(idp.Close)

	const subject = "admitted-subject"
	const member = "admitted-member"
	provider := &isolationProvider{}
	portal := httptest.NewUnstartedServer(nil)
	t.Cleanup(portal.Close)
	host := portal.Listener.Addr().String()
	cfg := config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: idp.URL, ClientID: "bento", ClientSecret: "test",
		Members:   map[auth.Identity]string{{Issuer: idp.URL, Subject: subject}: member},
		Retention: time.Hour, Kubernetes: config.Kubernetes{AppDomain: "env.test"},
	}
	handler, err := serverHandler(t.Context(), cfg, &workspace.Service{DB: db, Provider: provider, Template: "test"})
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()

	t.Run("SigningKeysUnavailable", func(t *testing.T) {
		// Exercise a cold key cache so signature verification must reach the IdP.
		before := captureLoginEffects(t, db, provider)
		keysDown.Store(true)
		t.Cleanup(func() { keysDown.Store(false) })
		attempt := beginPortalLogin(t, portal, idp.URL, subject)
		assertPortalFailure(t, attempt, http.StatusServiceUnavailable, "Identity service unavailable. Start a new login and try again.")
		assertLoginEffects(t, db, provider, before)
	})

	t.Run("SigningKeysResponseInterrupted", func(t *testing.T) {
		before := captureLoginEffects(t, db, provider)
		keysTruncated.Store(true)
		t.Cleanup(func() { keysTruncated.Store(false) })
		attempt := beginPortalLogin(t, portal, idp.URL, subject)
		assertPortalFailure(t, attempt, http.StatusServiceUnavailable, "Identity service unavailable. Start a new login and try again.")
		assertLoginEffects(t, db, provider, before)
	})

	holder := isolationLogin(t, portal, idp.URL, subject, "", http.StatusOK)
	workspaceID := isolationOpen(t, portal, holder)
	isolationSessionOwner(t, db, portal, holder, member)
	initial := captureLoginEffects(t, db, provider)
	if len(initial.allocations) != 1 {
		t.Fatalf("expected one existing sandbox, got %d", len(initial.allocations))
	}

	t.Run("NotAdmitted", func(t *testing.T) {
		attempt := beginPortalLogin(t, portal, idp.URL, "unknown-subject")
		prior := exchanges.Load()
		assertPortalFailure(t, attempt, http.StatusForbidden, "Member access required")
		if exchanges.Load() <= prior {
			t.Fatal("admission denial did not first exchange the authorization code")
		}
		assertLoginEffects(t, db, provider, initial)
	})

	t.Run("ExpiredAuthorizationCode", func(t *testing.T) {
		attempt := beginPortalLogin(t, portal, idp.URL, subject)
		// Invalidate the provider-side code while keeping the real portal state
		// and login cookie. The issuer returns OAuth invalid_grant for stale codes.
		if !expireCode(attempt.callback.Query().Get("code")) {
			t.Fatal("fixture did not issue the captured authorization code")
		}
		prior := exchanges.Load()
		assertPortalFailure(t, attempt, http.StatusUnauthorized, "Authorization code is invalid or expired. Start a new login.")
		if exchanges.Load() <= prior {
			t.Fatal("the portal did not submit the expired code to the issuer")
		}
		assertLoginEffects(t, db, provider, initial)
	})

	t.Run("CallbackReplay", func(t *testing.T) {
		attempt := beginPortalLogin(t, portal, idp.URL, subject)
		res := attempt.send(t)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" {
			t.Fatalf("first callback returned %d", res.StatusCode)
		}
		isolationSessionOwner(t, db, portal, attempt.client, member)
		isolationAccess(t, portal, attempt.client, workspaceID, http.StatusOK)
		afterSuccess := captureLoginEffects(t, db, provider)
		prior := exchanges.Load()

		// The established session keeps its original authorization through its
		// cookie. The repeated callback cannot redirect or issue any session.
		assertCallbackResponse(t, attempt.send(t), http.StatusBadRequest, "Invalid login callback")
		isolationSessionOwner(t, db, portal, attempt.client, member)

		// Even if a stale login cookie accompanies a duplicate, server-side
		// state has been consumed. There is no session in this separate client.
		duplicate := attempt.anonymousRetry(t)
		assertPortalFailure(t, duplicate, http.StatusBadRequest, "Invalid login state")
		if exchanges.Load() != prior {
			t.Fatal("replayed callback reached the token endpoint")
		}
		assertLoginEffects(t, db, provider, afterSuccess)
	})

	t.Run("IdentityServiceErrorCallback", func(t *testing.T) {
		before := captureLoginEffects(t, db, provider)
		attempt := beginPortalLogin(t, portal, idp.URL, subject)
		query := attempt.callback.Query()
		query.Del("code")
		query.Set("error", "temporarily_unavailable")
		query.Set("error_description", "internal issuer detail")
		attempt.callback.RawQuery = query.Encode()
		prior := exchanges.Load()
		assertPortalFailure(t, attempt, http.StatusServiceUnavailable, "Identity service unavailable. Start a new login and try again.")
		assertPortalFailure(t, attempt.anonymousRetry(t), http.StatusBadRequest, "Invalid login state")
		if exchanges.Load() != prior {
			t.Fatal("an issuer error callback attempted a code exchange")
		}
		assertLoginEffects(t, db, provider, before)
	})

	t.Run("MismatchedState", func(t *testing.T) {
		before := captureLoginEffects(t, db, provider)
		attempt := beginPortalLogin(t, portal, idp.URL, subject)
		mismatch := attempt
		callback := *attempt.callback
		q := callback.Query()
		q.Set("state", "unrelated-state")
		callback.RawQuery = q.Encode()
		mismatch.callback = &callback
		prior := exchanges.Load()
		assertPortalFailure(t, mismatch, http.StatusBadRequest, "Invalid login callback")
		if exchanges.Load() != prior {
			t.Fatal("callback with mismatched state reached the issuer")
		}
		assertLoginEffects(t, db, provider, before)
	})

	t.Run("IdentityServiceDisconnected", func(t *testing.T) {
		before := captureLoginEffects(t, db, provider)
		attempt := beginPortalLogin(t, portal, idp.URL, subject)
		disconnect.Store(true)
		t.Cleanup(func() { disconnect.Store(false) })
		prior := exchanges.Load()
		assertPortalFailure(t, attempt, http.StatusServiceUnavailable, "Identity service unavailable. Start a new login and try again.")
		if exchanges.Load() <= prior {
			t.Fatal("did not reach the disconnected token endpoint")
		}
		assertLoginEffects(t, db, provider, before)

		disconnect.Store(false)
		assertPortalFailure(t, attempt.anonymousRetry(t), http.StatusBadRequest, "Invalid login state")
		assertLoginEffects(t, db, provider, before)
		recovered := isolationLogin(t, portal, idp.URL, subject, "", http.StatusOK)
		isolationSessionOwner(t, db, portal, recovered, member)
		isolationAccess(t, portal, recovered, workspaceID, http.StatusOK)
		after := captureLoginEffects(t, db, provider)
		if !reflect.DeepEqual(before.admissions, after.admissions) ||
			!reflect.DeepEqual(before.workspaces, after.workspaces) ||
			!reflect.DeepEqual(before.allocations, after.allocations) {
			t.Fatal("recovery changed existing bindings or allocated another sandbox")
		}
	})
	isolationSessionOwner(t, db, portal, holder, member)
	isolationAccess(t, portal, holder, workspaceID, http.StatusOK)
}

type portalLoginAttempt struct {
	client   *http.Client
	portal   *httptest.Server
	callback *url.URL
	cookie   http.Cookie
}

func beginPortalLogin(t *testing.T, portal *httptest.Server, issuer, subject string) portalLoginAttempt {
	t.Helper()
	client := loginFailureClient(t, portal)
	client.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		switch {
		case req.URL.String() == portal.URL+"/login":
			return nil
		case req.URL.Scheme+"://"+req.URL.Host == issuer && req.URL.Path == "/authorize":
			q := req.URL.Query()
			q.Set("test_subject", subject)
			req.URL.RawQuery = q.Encode()
			return nil
		case req.URL.Scheme+"://"+req.URL.Host == portal.URL && req.URL.Path == "/auth/callback":
			return http.ErrUseLastResponse
		default:
			t.Errorf("unexpected login redirect to %s", req.URL.Path)
			return http.ErrUseLastResponse
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, portal.URL+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	callback, err := res.Location()
	if err != nil || res.StatusCode != http.StatusSeeOther || callback.Path != "/auth/callback" ||
		callback.Query().Get("state") == "" || callback.Query().Get("code") == "" {
		t.Fatalf("did not capture a complete portal callback (status=%d, err=%v)", res.StatusCode, err)
	}
	client.CheckRedirect = stopLoginRedirect
	for _, cookie := range client.Jar.Cookies(callback) {
		if cookie.Name == loginAttemptCookie {
			return portalLoginAttempt{client, portal, callback, *cookie}
		}
	}
	t.Fatal("portal did not issue a login cookie")
	return portalLoginAttempt{}
}

func loginFailureClient(t *testing.T, portal *httptest.Server) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: portal.Client().Transport, Jar: jar, Timeout: 15 * time.Second, CheckRedirect: stopLoginRedirect}
}

func stopLoginRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (a portalLoginAttempt) send(t *testing.T) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, a.callback.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (a portalLoginAttempt) anonymousRetry(t *testing.T) portalLoginAttempt {
	t.Helper()
	a.client = loginFailureClient(t, a.portal)
	a.client.Jar.SetCookies(a.callback, []*http.Cookie{&a.cookie})
	return a
}

func assertPortalFailure(t *testing.T, attempt portalLoginAttempt, status int, message string) {
	t.Helper()
	assertCallbackResponse(t, attempt.send(t), status, message)
	isolationSessionOwner(t, nil, attempt.portal, attempt.client, "")
	isolationRequest(t, attempt.client, attempt.portal, "GET", "/api/v1/workspaces/default", nil, http.StatusUnauthorized)
	isolationRequest(t, attempt.client, attempt.portal, "POST", "/api/v1/workspaces/default/open", nil, http.StatusUnauthorized)
}

func assertCallbackResponse(t *testing.T, res *http.Response, status int, message string) {
	t.Helper()
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status || strings.TrimSpace(string(body)) != message {
		t.Fatalf("callback got %d %q, want %d %q (%v)", res.StatusCode, body, status, message, err)
	}
	if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Location") != "" {
		t.Fatal("failed callback was cacheable or redirected")
	}
	for _, cookie := range res.Cookies() {
		if cookie.Name == bentoSessionCookie {
			t.Fatal("failed callback wrote a session cookie")
		}
	}
}

type portalLoginEffects struct {
	sessions, admissions, workspaces string
	allocations                      []environment.Allocation
}

func captureLoginEffects(t *testing.T, db *sql.DB, provider *isolationProvider) portalLoginEffects {
	t.Helper()
	var out portalLoginEffects
	// Compare row contents as well as counts to catch a replaced session or
	// reassigned binding, including a replacement that preserves cardinality.
	err := db.QueryRowContext(t.Context(), `
SELECT
    (SELECT COALESCE(jsonb_agg(to_jsonb(s) ORDER BY session_id), '[]') FROM bento_login_sessions s),
    (SELECT COALESCE(jsonb_agg(to_jsonb(a) ORDER BY member_id), '[]') FROM bento_member_admissions a),
    (SELECT COALESCE(jsonb_agg(to_jsonb(w) ORDER BY member_id), '[]') FROM default_workspace w)
`).Scan(&out.sessions, &out.admissions, &out.workspaces)
	if err != nil {
		t.Fatal(err)
	}
	out.allocations = provider.snapshot()
	return out
}

func assertLoginEffects(t *testing.T, db *sql.DB, provider *isolationProvider, before portalLoginEffects) {
	t.Helper()
	after := captureLoginEffects(t, db, provider)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("failed login changed state: sessions=%t admissions=%t workspaces=%t allocations=%t",
			before.sessions != after.sessions, before.admissions != after.admissions,
			before.workspaces != after.workspaces, !reflect.DeepEqual(before.allocations, after.allocations))
	}
}
