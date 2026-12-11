package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	_ "github.com/lib/pq"
	"golang.org/x/oauth2"
)

func TestLoginLifecycle(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema, err := os.ReadFile("schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://portal.example"
	type flow struct{ issuer, nonce, challenge string }
	var pending atomic.Pointer[flow]
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]string{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys"})
		case "/keys":
			json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey}}})
		case "/token":
			login := pending.Load()
			if r.FormValue("redirect_uri") != origin+"/auth/callback" || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != login.challenge {
				http.Error(w, "PKCE or redirect mismatch", http.StatusBadRequest)
				return
			}
			code := r.FormValue("code")
			nonce, audience, issuer := login.nonce, "client", login.issuer
			switch code {
			case "wrong-nonce":
				nonce = "other"
			case "wrong-audience":
				audience = "other"
			case "wrong-issuer":
				issuer = "https://other.example"
			}
			payload, _ := json.Marshal(map[string]any{"iss": issuer, "sub": code, "aud": audience, "nonce": nonce, "exp": time.Now().Add(time.Minute).Unix()})
			signed, _ := signer.Sign(payload)
			raw, _ := signed.CompactSerialize()
			json.NewEncoder(w).Encode(map[string]string{"access_token": "unused", "token_type": "Bearer", "id_token": raw})
		default:
			http.NotFound(w, r)
		}
	}))
	defer idp.Close()
	aliceID, bobID := "member-a-"+rand.Text(), "member-b-"+rand.Text()
	members := map[Identity]string{{Issuer: idp.URL, Subject: "alice"}: aliceID, {Issuer: idp.URL, Subject: "bob"}: bobID}
	ctx := context.Background()
	var revoked Session
	service := func() *Auth {
		t.Helper()
		a, err := New(ctx, idp.URL, "client", "secret", origin, members, db, func(s Session) { revoked = s })
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	mux := http.NewServeMux()
	auth := service()
	auth.Register(mux)
	t.Run("SharedAttempt", func(t *testing.T) {
		checkSharedLoginAttempt(t, auth, service())
	})
	callbackReplica := http.NewServeMux()
	service().Register(callbackReplica)
	request := func(method, path, from string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, nil)
		r.Header.Set("Origin", from)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		if r.URL.Path == "/auth/callback" {
			callbackReplica.ServeHTTP(w, r)
		} else {
			mux.ServeHTTP(w, r)
		}
		return w
	}
	login := func(subject string, want int) string {
		t.Helper()
		start := request("GET", "/login", "").Result()
		u, err := start.Location()
		if err != nil || start.StatusCode != 303 || u.Path != "/authorize" {
			t.Fatalf("invalid login redirect: %v %v", u, err)
		}
		query := u.Query()
		pending.Store(&flow{idp.URL, query.Get("nonce"), query.Get("code_challenge")})
		path := "/auth/callback?code=" + subject + "&state=" + query.Get("state")
		cookie := start.Cookies()[0]
		if request("GET", path, "").Code != 400 {
			t.Fatal("callback without browser cookie was accepted")
		}
		response := request("GET", path, "", cookie)
		if response.Code != want || request("GET", path, "", cookie).Code != 400 {
			t.Fatalf("callback for %s: got %d, want %d, or replay was accepted", subject, response.Code, want)
		}
		for _, c := range response.Result().Cookies() {
			if c.Name == sessionCookie {
				if want != 303 || !c.Secure || !c.HttpOnly || c.Domain != "" {
					t.Fatal("unexpected session cookie")
				}
				return c.Value
			}
		}
		if want == 303 {
			t.Fatal("session cookie missing")
		}
		return ""
	}
	login("unapproved", 403)
	login("wrong-nonce", 401)
	login("wrong-audience", 401)
	login("wrong-issuer", 401)
	alice, bob := login("alice", 303), login("bob", 303)
	other := service()
	for token, member := range map[string]string{alice: aliceID, bob: bobID} {
		if got, ok := other.LookupSession(ctx, sessionID(token)); !ok || got.MemberID != member {
			t.Fatalf("session unavailable from fresh service: %+v", got)
		}
	}
	cookie := &http.Cookie{Name: sessionCookie, Value: alice}
	if request("POST", "/logout", "https://other.example", cookie).Code != 403 || request("POST", "/logout", origin, cookie).Code != 303 {
		t.Fatal("unexpected logout status")
	}
	if _, ok := other.LookupSession(ctx, sessionID(alice)); ok || revoked != (Session{aliceID, sessionID(alice)}) {
		t.Fatal("logout did not revoke persisted session and notify Gateway")
	}
	if _, ok := other.LookupSession(ctx, sessionID(bob)); !ok {
		t.Fatal("logging out Alice revoked Bob")
	}
	next := login("alice", 303)
	if got, ok := other.LookupSession(ctx, sessionID(next)); !ok || got.MemberID != aliceID || next == alice {
		t.Fatal("relogin did not preserve member with a fresh session")
	}
}

func checkSharedLoginAttempt(t *testing.T, first, second *Auth) {
	t.Helper()
	ctx := t.Context()
	const nonce, verifier = "nonce", "verifier"
	state := rand.Text()
	if err := first.saveLoginAttempt(ctx, state, nonce, verifier); err != nil {
		t.Fatal(err)
	}

	for _, config := range []struct {
		issuer, client, callback string
	}{
		{"https://other.example", first.oauth.ClientID, first.oauth.RedirectURL},
		{first.issuer, "other-client", first.oauth.RedirectURL},
		{first.issuer, first.oauth.ClientID, "https://other.example/auth/callback"},
	} {
		foreign := &Auth{db: first.db, issuer: config.issuer,
			oauth: oauth2.Config{ClientID: config.client, RedirectURL: config.callback}}
		if _, _, err := foreign.consumeLoginAttempt(ctx, state); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("mismatched configuration consumed the login attempt: %v", err)
		}
	}

	type result struct {
		nonce, verifier string
		err             error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for _, replica := range []*Auth{first, second} {
		go func() {
			<-start
			n, v, err := replica.consumeLoginAttempt(ctx, state)
			results <- result{n, v, err}
		}()
	}
	close(start)
	var consumed, rejected int
	for range 2 {
		got := <-results
		switch {
		case got.err == nil && got.nonce == nonce && got.verifier == verifier:
			consumed++
		case errors.Is(got.err, sql.ErrNoRows):
			rejected++
		default:
			t.Fatalf("unexpected concurrent consume result: %v", got.err)
		}
	}
	if consumed != 1 || rejected != 1 {
		t.Fatalf("concurrent consumption: %d successes, %d rejections", consumed, rejected)
	}

	expired := rand.Text()
	if err := first.saveLoginAttempt(ctx, expired, nonce, verifier); err != nil {
		t.Fatal(err)
	}
	if _, err := first.db.ExecContext(ctx, `UPDATE bento_login_attempts
		SET expires_at = clock_timestamp() - interval '1 second' WHERE state_digest = $1`, sessionID(expired)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := second.consumeLoginAttempt(ctx, expired); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expired login attempt was accepted: %v", err)
	}
	next := rand.Text()
	if err := second.saveLoginAttempt(ctx, next, nonce, verifier); err != nil {
		t.Fatal(err)
	}
	if _, _, err := first.consumeLoginAttempt(ctx, next); err != nil {
		t.Fatal(err)
	}
	var exists bool
	err := first.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM bento_login_attempts WHERE state_digest = $1)`, sessionID(expired)).Scan(&exists)
	if err != nil || exists {
		t.Fatalf("expired login attempt was not cleaned up: exists=%t err=%v", exists, err)
	}
}
