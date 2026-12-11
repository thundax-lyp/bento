package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
	"golang.org/x/oauth2"
)

type admissionProvider struct {
	mu          sync.Mutex
	allocations []environment.Allocation
}

func (p *admissionProvider) Ensure(_ context.Context, a environment.Allocation) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.allocations = append(p.allocations, a)
	return nil
}

func (p *admissionProvider) snapshot() []environment.Allocation {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]environment.Allocation(nil), p.allocations...)
}

func (p *admissionProvider) Inspect(_ context.Context, a environment.Allocation) (environment.Observation, error) {
	return environment.Observation{
		Allocation: a, Volume: "test-volume", MountedVolume: "test-volume", DSHReady: true,
		Binding: environment.Binding{Instance: "test-instance", Version: "1", Target: "http://upstream.test",
			AppURL: "https://" + a.WorkspaceID + ".env.test"},
	}, nil
}

func TestAdmissionHTTP(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	suffix := strings.ToLower(rand.Text())
	operator, ordinary, candidate := "operator-"+suffix, "ordinary-"+suffix, "candidate-"+suffix
	idp := admissionIssuer(t)
	defer idp.Close()
	p := &admissionProvider{}
	start := func() *httptest.Server {
		t.Helper()
		srv := httptest.NewUnstartedServer(nil)
		host := srv.Listener.Addr().String()
		cfg := config{
			origin: "https://" + host, portalHost: host, issuer: idp.URL, clientID: "bento", clientSecret: "test",
			members: map[auth.Identity]string{
				{Issuer: idp.URL, Subject: operator}: operator,
				{Issuer: idp.URL, Subject: ordinary}: ordinary,
			},
			operators: map[string]bool{operator: true}, retention: time.Hour,
			kubernetes: environment.Kubernetes{AppDomain: "env.test"},
		}
		handler, err := serverHandler(t.Context(), cfg, &workspace.Service{DB: db, Provider: p, Template: "test"})
		if err != nil {
			srv.Close()
			t.Fatal(err)
		}
		srv.Config.Handler = handler
		srv.StartTLS()
		return srv
	}
	server := start()
	defer server.Close()

	request := func(client *http.Client, method, target string, headers map[string]string, body []byte, want int) []byte {
		t.Helper()
		r, err := http.NewRequest(method, target, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for key, value := range headers {
			if key == "Host" {
				r.Host = value
			} else {
				r.Header.Set(key, value)
			}
		}
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d; body=%s, err=%v", method, r.URL.Path, resp.StatusCode, want, data, err)
		}
		return data
	}
	login := func(srv *httptest.Server, subject string, want int) *http.Client {
		t.Helper()
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		client := &http.Client{Transport: srv.Client().Transport, Jar: jar, Timeout: 5 * time.Second}
		client.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
			if r.URL.Host == idp.Listener.Addr().String() && r.URL.Path == "/authorize" {
				query := r.URL.Query()
				query.Set("test_subject", subject)
				r.URL.RawQuery = query.Encode()
			}
			return nil
		}
		request(client, "GET", srv.URL+"/login", nil, nil, want)
		return client
	}
	headers := map[string]string{"Origin": server.URL, "Content-Type": "application/json"}
	admit := func(client *http.Client, issuer, subject, reason string, want int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"issuer": issuer, "subject": subject, "reason": reason})
		data := request(client, "POST", server.URL+"/api/v1/ops/members", headers, body, want)
		if want != 200 {
			return ""
		}
		var out struct{ MemberID, Issuer, Subject, MemberState string }
		if err := json.Unmarshal(data, &out); err != nil || out.MemberID == "" || out.MemberState != "active" ||
			out.Issuer != issuer || out.Subject != subject {
			t.Fatalf("invalid admission result: %s", data)
		}
		return out.MemberID
	}

	login(server, candidate, 403)
	ops := login(server, operator, 200)
	member := login(server, ordinary, 200)
	admit(server.Client(), idp.URL, candidate, "approved", 401)
	admit(member, idp.URL, candidate, "approved", 403)
	admit(ops, "https://untrusted.example", candidate, "approved", 400)
	request(ops, "POST", server.URL+"/api/v1/ops/members", map[string]string{"Sec-Fetch-Site": "cross-site"}, nil, 403)
	login(server, candidate, 403)
	if got := admit(ops, idp.URL, ordinary, "existing member", 200); got != ordinary {
		t.Fatalf("file identity changed to %q", got)
	}
	id := admit(ops, idp.URL, candidate, "approved", 200)
	if replay := admit(ops, idp.URL, candidate, "replay", 200); replay != id {
		t.Fatalf("admission changed identity: %s -> %s", id, replay)
	}
	var issuer, subject, reason, actor string
	err = db.QueryRow(`SELECT issuer, subject, reason, actor_id FROM bento_member_admissions WHERE member_id = $1`, id).
		Scan(&issuer, &subject, &reason, &actor)
	if err != nil || issuer != idp.URL || subject != candidate || reason != "approved" || actor != operator {
		t.Fatalf("admission record mismatch: %q %q %q %q %v", issuer, subject, reason, actor, err)
	}

	fresh := start()
	defer fresh.Close()
	newMember := login(fresh, candidate, 200)
	base := fresh.URL + "/api/v1/workspaces/default"
	summary := request(newMember, "GET", base, nil, nil, 200)
	if !bytes.Contains(summary, []byte(`"workspaceState":"uninitialized"`)) || len(p.snapshot()) != 0 {
		t.Fatalf("admission or login allocated a Workspace: %s", summary)
	}
	request(newMember, "POST", base+"/open", map[string]string{"Origin": fresh.URL, "Idempotency-Key": "open"}, nil, 202)
	summary = request(newMember, "GET", base, nil, nil, 200)
	allocations := p.snapshot()
	if !bytes.Contains(summary, []byte(`"environmentState":"ready"`)) || len(allocations) != 1 || allocations[0].MemberID != id {
		t.Fatalf("unexpected first open: %s, allocations=%+v", summary, allocations)
	}

	ticket := request(newMember, "POST", fresh.URL+"/api/v1/workspaces/"+allocations[0].WorkspaceID+"/access",
		map[string]string{"Origin": fresh.URL}, nil, 200)
	var access struct{ EntryURL string }
	if err := json.Unmarshal(ticket, &access); err != nil {
		t.Fatal(err)
	}
	entry, err := url.Parse(access.EntryURL)
	if err != nil || entry.Host == "" || entry.Query().Get("ticket") == "" {
		t.Fatalf("bad entry URL: %v", err)
	}

	headers["Idempotency-Key"] = "exit"
	exitPath := "/api/v1/ops/members/" + id + "/exit"
	exitBody := []byte(`{"reason":"departed"}`)
	exited := request(ops, "POST", server.URL+exitPath, headers, exitBody, 202)
	replay := request(ops, "POST", server.URL+exitPath, headers, exitBody, 202)
	if !bytes.Equal(exited, replay) {
		t.Fatalf("exit retry changed the original operation: %s / %s", exited, replay)
	}
	var exit struct{ OperationID string }
	if err := json.Unmarshal(exited, &exit); err != nil || exit.OperationID == "" {
		t.Fatalf("missing exit operation: %s", exited)
	}
	delete(headers, "Idempotency-Key")
	admit(ops, idp.URL, candidate, "approved again", 409)
	login(fresh, candidate, 403)
	request(newMember, "GET", base, nil, nil, 401)
	t.Run("WorkspaceDisposition", func(t *testing.T) {
		var rejoined *http.Client
		openHeaders := map[string]string{"Origin": fresh.URL, "Idempotency-Key": "rejoin"}
		testWorkspaceDisposition(t, db, server, ops, member, newMember, operator, id, allocations[0].WorkspaceID, func() {
			restorePath := server.URL + "/api/v1/ops/member-exits/" + exit.OperationID + "/restore"
			body, _ := json.Marshal(map[string]string{"issuer": idp.URL, "subject": candidate, "reason": "rejoin approved"})
			wrong, _ := json.Marshal(map[string]string{"issuer": idp.URL, "subject": ordinary, "reason": "rejoin approved"})
			request(server.Client(), "POST", restorePath, headers, body, 401)
			request(member, "POST", restorePath, headers, body, 403)
			request(ops, "POST", restorePath, map[string]string{"Sec-Fetch-Site": "cross-site"}, body, 403)
			request(ops, "POST", restorePath, headers, wrong, 409)
			first := request(ops, "POST", restorePath, headers, body, 200)
			retry := request(ops, "POST", restorePath, headers, body, 200)
			var restored struct{ MemberID string }
			if err := json.Unmarshal(first, &restored); err != nil || restored.MemberID != id || !bytes.Equal(first, retry) {
				t.Fatalf("explicit restoration changed owner or result: %s / %s", first, retry)
			}
			rejoined = login(fresh, candidate, 200)
			request(newMember, "GET", base, nil, nil, 401)
			request(rejoined, "POST", base+"/open", openHeaders, nil, 409)
			if len(p.snapshot()) != 1 {
				t.Fatal("a second allocation reached the Provider during destruction")
			}
		})
		request(rejoined, "POST", base+"/open", openHeaders, nil, 202)
		request(rejoined, "POST", base+"/open", openHeaders, nil, 202)
		request(rejoined, "GET", base, nil, nil, 200)
		current := p.snapshot()
		if len(current) != 2 || current[1].WorkspaceID == current[0].WorkspaceID ||
			current[1].Key == current[0].Key || current[1].MemberID != id {
			t.Fatalf("replacement allocation reused the original binding or changed owner: %+v", current)
		}
		request(newMember, "GET", base, nil, nil, 401)
		headers["Idempotency-Key"] = "exit"
		request(ops, "POST", server.URL+exitPath, headers, exitBody, 202)
		request(rejoined, "GET", base, nil, nil, 200)
		request(rejoined, "GET", fresh.URL+entry.RequestURI(), map[string]string{"Host": entry.Host}, nil, 404)
		headers["Idempotency-Key"] = "second-exit"
		request(ops, "POST", server.URL+exitPath, headers, exitBody, 202)
		request(ops, "POST", server.URL+"/api/v1/ops/member-exits/"+exit.OperationID+"/restore", headers,
			[]byte(`{"issuer":"`+idp.URL+`","subject":"`+candidate+`","reason":"rejoin approved"}`), 409)
		request(rejoined, "GET", base, nil, nil, 401)
	})
	t.Run("RetainedWorkspace", func(t *testing.T) {
		headers["Idempotency-Key"] = "retained-exit"
		target := server.URL + "/api/v1/ops/members/" + ordinary + "/exit"
		memberBase := server.URL + "/api/v1/workspaces/default"
		openHeaders := map[string]string{"Origin": server.URL, "Idempotency-Key": "first-open"}
		request(member, "POST", memberBase+"/open", openHeaders, nil, 202)
		request(member, "GET", memberBase, nil, nil, 200)
		data := request(ops, "POST", target, headers, exitBody, 202)
		var exit struct{ OperationID string }
		if err := json.Unmarshal(data, &exit); err != nil || exit.OperationID == "" {
			t.Fatalf("missing exit operation: %s", data)
		}
		body, _ := json.Marshal(map[string]string{"issuer": idp.URL, "subject": ordinary, "reason": "rejoin approved"})
		request(ops, "POST", server.URL+"/api/v1/ops/member-exits/"+exit.OperationID+"/restore", headers, body, 200)
		rejoined := login(server, ordinary, 200)
		request(member, "GET", memberBase, nil, nil, 401)
		openHeaders["Idempotency-Key"] = "retained-reopen"
		request(rejoined, "POST", memberBase+"/open", openHeaders, nil, 409)
		exec := func(query string) {
			t.Helper()
			if _, err := db.Exec(query, exit.OperationID); err != nil {
				t.Fatal(err)
			}
		}
		// Simulate the worker's durable, matching fence confirmation.
		exec(`UPDATE workspace_close_operation SET status = 'succeeded'
 WHERE operation_id = (SELECT close_operation_id FROM workspace_member_exit WHERE operation_id = $1)`)
		exec(`UPDATE default_workspace SET closing = false, released = true
 WHERE workspace_id = (SELECT workspace_id FROM workspace_member_exit WHERE operation_id = $1)`)
		exec(`UPDATE workspace_member_exit SET retain_until = now() - interval '1 second' WHERE operation_id = $1`)
		request(rejoined, "POST", memberBase+"/open", openHeaders, nil, 409)
		exec(`UPDATE workspace_member_exit SET retain_until = now() + interval '1 hour' WHERE operation_id = $1`)
		before := len(p.snapshot())
		first := request(rejoined, "POST", memberBase+"/open", openHeaders, nil, 202)
		retry := request(rejoined, "POST", memberBase+"/open", openHeaders, nil, 202)
		var matched bool
		err := db.QueryRow(`SELECT EXISTS (
 SELECT 1 FROM workspace_reopen_operation r JOIN workspace_member_exit e USING (workspace_id, close_operation_id)
 WHERE e.operation_id = $1 AND r.idempotency_key = 'retained-reopen')`, exit.OperationID).Scan(&matched)
		if err != nil || !matched || len(p.snapshot()) != before || !bytes.Equal(first, retry) {
			t.Fatalf("retained reopen failed to reserve the original release: matched=%t err=%v", matched, err)
		}
	})
}

func admissionIssuer(t *testing.T) *httptest.Server {
	t.Helper()
	server, _ := admissionIssuerWithFaults(t, nil)
	return server
}

func admissionIssuerWithFaults(t *testing.T, intercept func(http.ResponseWriter, *http.Request) bool) (*httptest.Server, func(string) bool) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	handler, discard, err := admissionIssuerHandler(key, intercept)
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(handler), discard
}

func admissionIssuerHandler(key *rsa.PrivateKey, intercept func(http.ResponseWriter, *http.Request) bool) (http.Handler, func(string) bool, error) {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		return nil, nil, err
	}
	type attempt struct{ subject, nonce, challenge, issuerOverride string }
	var pending sync.Map
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if intercept != nil && intercept(w, r) {
			return
		}
		issuer := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys"})
		case "/keys":
			_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey}}})
		case "/authorize":
			q := r.URL.Query()
			code := rand.Text()
			subject := q.Get("test_subject")
			if cookie, err := r.Cookie("test_subject"); subject == "" && err == nil {
				subject = cookie.Value
			}
			pending.Store(code, attempt{subject, q.Get("nonce"), q.Get("code_challenge"), q.Get("test_issuer")})
			callback := q.Get("redirect_uri") + "?code=" + code + "&state=" + url.QueryEscape(q.Get("state"))
			http.Redirect(w, r, callback, http.StatusSeeOther)
		case "/token":
			saved, ok := pending.LoadAndDelete(r.FormValue("code"))
			if !ok || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != saved.(attempt).challenge {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
				return
			}
			a := saved.(attempt)
			if a.issuerOverride != "" {
				issuer = a.issuerOverride
			}
			payload, _ := json.Marshal(map[string]any{"iss": issuer, "sub": a.subject, "email": "shared@example.test", "email_verified": true, "aud": "bento", "nonce": a.nonce, "exp": time.Now().Add(time.Minute).Unix()})
			jws, err := signer.Sign(payload)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			token, _ := jws.CompactSerialize()
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "test", "token_type": "Bearer", "id_token": token})
		default:
			http.NotFound(w, r)
		}
	})
	return handler, func(code string) bool {
		_, issued := pending.LoadAndDelete(code)
		return issued
	}, nil
}
