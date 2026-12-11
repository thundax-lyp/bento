package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

func TestSameEmailIdentityIsolation(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db := isolationDatabase(t, dsn)
	oldIssuer, newIssuer := admissionIssuer(t), admissionIssuer(t)
	t.Cleanup(oldIssuer.Close)
	t.Cleanup(newIssuer.Close)

	suffix := strings.ToLower(rand.Text())
	oldOperator, newOperator := "old-operator-"+suffix, "new-operator-"+suffix
	preseeded, subjectA, subjectB := "preseeded-"+suffix, "a-"+suffix, "b-"+suffix
	provider := &isolationProvider{}
	start := func(issuer, operator string, entries map[string]string, conflict bool) *httptest.Server {
		t.Helper()
		directory := make([]map[string]string, 0, len(entries))
		for subject, id := range entries {
			directory = append(directory, map[string]string{"issuer": issuer, "subject": subject, "memberId": id})
		}
		body, err := json.Marshal(directory)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "members.json")
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		members, err := config.LoadMembers(path, issuer)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewUnstartedServer(nil)
		host := srv.Listener.Addr().String()
		cfg := config.Config{
			Origin: "https://" + host, PortalHost: host, Issuer: issuer, ClientID: "bento", ClientSecret: "test",
			Members: members, Operators: map[string]bool{operator: true}, Retention: time.Hour,
			Kubernetes: config.Kubernetes{AppDomain: "env.test"},
		}
		handler, err := serverHandler(t.Context(), cfg, &workspace.Service{DB: db, Provider: provider, Template: "test"})
		if conflict {
			srv.Close()
			if err == nil || !strings.Contains(err.Error(), "conflicts with an existing identity binding") {
				t.Fatalf("expected directory binding conflict, got %v", err)
			}
			return nil
		}
		if err != nil {
			srv.Close()
			t.Fatal(err)
		}
		srv.Config.Handler = handler
		srv.StartTLS()
		t.Cleanup(srv.Close)
		return srv
	}

	old := start(oldIssuer.URL, oldOperator, map[string]string{oldOperator: oldOperator, preseeded: preseeded}, false)
	ops := isolationLogin(t, old, oldIssuer.URL, oldOperator, "", 200)
	legacy := isolationLogin(t, old, oldIssuer.URL, preseeded, "", 200)
	legacyWorkspace := isolationOpen(t, old, legacy)
	isolationSessionOwner(t, db, old, legacy, preseeded)

	// The fixtures always issue the same verified email, including for both subjects
	// below. Admission and allocation must still occur independently.
	idA := isolationAdmit(t, old, ops, oldIssuer.URL, subjectA, 200)
	a := isolationLogin(t, old, oldIssuer.URL, subjectA, "", 200)
	workspaceA := isolationOpen(t, old, a)

	counts := func() (int, int) {
		t.Helper()
		var sessions, workspaces int
		if err := db.QueryRow(`SELECT (SELECT count(*) FROM bento_login_sessions),
   (SELECT count(*) FROM default_workspace)`).Scan(&sessions, &workspaces); err != nil {
			t.Fatal(err)
		}
		return sessions, workspaces
	}
	assertUnchanged := func(sessionCount, workspaceCount, allocations int) {
		t.Helper()
		sessions, workspaces := counts()
		if sessions != sessionCount || workspaces != workspaceCount || len(provider.snapshot()) != allocations {
			t.Fatalf("unexpected side effects: sessions=%d, workspaces=%d, allocations=%v",
				sessions, workspaces, provider.snapshot())
		}
	}
	sessions, workspaces := counts()
	denied := isolationLogin(t, old, oldIssuer.URL, subjectB, "", 403)
	isolationRequest(t, denied, old, "GET", "/api/v1/workspaces/default", nil, 401)
	isolationRequest(t, denied, old, "POST", "/api/v1/workspaces/default/open", nil, 401)
	isolationAccess(t, old, denied, workspaceA, 401)
	isolationSessionOwner(t, db, old, denied, "")
	isolationSessionOwner(t, db, old, a, idA)
	isolationAccess(t, old, a, workspaceA, 200)
	assertUnchanged(sessions, workspaces, 2)

	idB := isolationAdmit(t, old, ops, oldIssuer.URL, subjectB, 200)
	b := isolationLogin(t, old, oldIssuer.URL, subjectB, "", 200)
	workspaceB := isolationOpen(t, old, b)
	if idA == idB || workspaceA == workspaceB {
		t.Fatalf("same-email identities shared an owner or Workspace: %s, %s / %s, %s", idA, idB, workspaceA, workspaceB)
	}
	isolationSessionOwner(t, db, old, b, idB)
	isolationAccess(t, old, a, workspaceB, 404)
	isolationAccess(t, old, b, workspaceA, 404)
	isolationAccess(t, old, b, legacyWorkspace, 404)
	isolationAccess(t, old, b, workspaceB, 200)
	isolationAdmit(t, old, b, oldIssuer.URL, "unapproved", 403)

	// A directory reload must not turn its local entries into permanent admissions.
	reloaded := start(oldIssuer.URL, oldOperator, map[string]string{oldOperator: oldOperator}, false)
	isolationLogin(t, reloaded, oldIssuer.URL, preseeded, "", 403)
	relogin := isolationLogin(t, reloaded, oldIssuer.URL, subjectB, "", 200)
	isolationAccess(t, reloaded, relogin, workspaceB, 200)

	// The old issuer configuration rejects a foreign issuer even for the original
	// subject and email. A new configured issuer gets its own admission namespace.
	sessions, workspaces = counts()
	wrongIssuer := isolationLogin(t, old, oldIssuer.URL, subjectA, newIssuer.URL, 401)
	isolationSessionOwner(t, db, old, wrongIssuer, "")
	isolationAdmit(t, old, ops, newIssuer.URL, subjectA, 400)
	assertUnchanged(sessions, workspaces, 3)

	// Neither a preapproved member ID nor an explicitly admitted one can be
	// transferred by replacing the directory when switching issuers.
	for _, existingID := range []string{preseeded, idA, oldOperator} {
		start(newIssuer.URL, newOperator, map[string]string{newOperator: newOperator, subjectA: existingID}, true)
	}
	// The other direction of the uniqueness check prevents ACLs and resources
	// from being split by pointing a previously bound subject at a different ID.
	start(oldIssuer.URL, oldOperator, map[string]string{oldOperator: oldOperator, preseeded: "replacement-" + suffix}, true)
	switched := start(newIssuer.URL, newOperator, map[string]string{newOperator: newOperator}, false)
	newOps := isolationLogin(t, switched, newIssuer.URL, newOperator, "", 200)
	sessions, workspaces = counts()
	denied = isolationLogin(t, switched, newIssuer.URL, subjectA, "", 403)
	isolationSessionOwner(t, db, switched, denied, "")
	isolationAccess(t, switched, denied, workspaceA, 401)
	assertUnchanged(sessions, workspaces, 3)
	newID := isolationAdmit(t, switched, newOps, newIssuer.URL, subjectA, 200)
	newA := isolationLogin(t, switched, newIssuer.URL, subjectA, "", 200)
	newWorkspace := isolationOpen(t, switched, newA)
	if newID == idA || newWorkspace == workspaceA {
		t.Fatalf("issuer change reused an owner or Workspace: %s / %s", newID, newWorkspace)
	}
	isolationAccess(t, switched, newA, workspaceA, 404)
	isolationAccess(t, switched, newA, legacyWorkspace, 404)
	isolationAccess(t, switched, newA, newWorkspace, 200)
	isolationAdmit(t, switched, newA, newIssuer.URL, "unapproved", 403)
	isolationSessionOwner(t, db, switched, newA, newID)
	for _, own := range []struct {
		client            *http.Client
		member, workspace string
	}{{a, idA, workspaceA}, {b, idB, workspaceB}, {legacy, preseeded, legacyWorkspace}} {
		isolationAccess(t, old, own.client, own.workspace, 200)
		isolationSessionOwner(t, db, old, own.client, own.member)
	}

	expected := []struct {
		issuer, subject, member, actor, workspace string
		directoryOnly                             bool
	}{
		{oldIssuer.URL, preseeded, preseeded, "", legacyWorkspace, true},
		{oldIssuer.URL, subjectA, idA, oldOperator, workspaceA, false},
		{oldIssuer.URL, subjectB, idB, oldOperator, workspaceB, false},
		{newIssuer.URL, subjectA, newID, newOperator, newWorkspace, false},
	}
	allocations := provider.snapshot()
	if len(allocations) != len(expected) {
		t.Fatalf("unexpected allocations: %+v", allocations)
	}
	for i, want := range expected {
		if a := allocations[i]; a.MemberID != want.member || a.WorkspaceID != want.workspace {
			t.Fatalf("allocation %d crossed owners: %+v", i, a)
		}
		var member, actor, workspace, instance, volume string
		var directoryOnly bool
		err := db.QueryRow(`SELECT a.member_id, a.actor_id, a.directory_only, w.workspace_id, w.instance, w.volume
			FROM bento_member_admissions a JOIN default_workspace w USING (member_id)
			WHERE issuer = $1 AND subject = $2`, want.issuer, want.subject).
			Scan(&member, &actor, &directoryOnly, &workspace, &instance, &volume)
		if err != nil || member != want.member || actor != want.actor || directoryOnly != want.directoryOnly ||
			workspace != want.workspace || instance != "instance-"+workspace || volume != "volume-"+workspace {
			t.Fatalf("wrong durable owner for %s / %s: %s %s %t %s %s %s (%v)",
				want.issuer, want.subject, member, actor, directoryOnly, workspace, instance, volume, err)
		}
	}

	// An operator can explicitly admit the original identity after removing its
	// directory entry. It must keep its original Workspace and durable member ID.
	reloadedOps := isolationLogin(t, reloaded, oldIssuer.URL, oldOperator, "", 200)
	if got := isolationAdmit(t, reloaded, reloadedOps, oldIssuer.URL, preseeded, 200); got != preseeded {
		t.Fatalf("re-admission changed the original member ID to %q", got)
	}
	restored := isolationLogin(t, reloaded, oldIssuer.URL, preseeded, "", 200)
	isolationSessionOwner(t, db, reloaded, restored, preseeded)
	isolationAccess(t, reloaded, restored, legacyWorkspace, 200)
	var directoryOnly bool
	var actor string
	err := db.QueryRow(`SELECT directory_only, actor_id FROM bento_member_admissions
  WHERE issuer = $1 AND subject = $2 AND member_id = $3`, oldIssuer.URL, preseeded, preseeded).Scan(&directoryOnly, &actor)
	if err != nil || directoryOnly || actor != oldOperator || len(provider.snapshot()) != len(expected) {
		t.Fatalf("re-admission failed to preserve the original binding: directory-only=%t actor=%q err=%v", directoryOnly, actor, err)
	}

}

func isolationRequest(t *testing.T, client *http.Client, server *httptest.Server, method, path string, body []byte, status int) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if method == "POST" {
		req.Header.Set("Origin", server.URL)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "initial-open")
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf("%s %s: got %d, want %d, body=%s, err=%v", method, path, res.StatusCode, status, data, err)
	}
	return data
}

func isolationLogin(t *testing.T, server *httptest.Server, issuer, subject, issuingAs string, status int) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: server.Client().Transport, Jar: jar, Timeout: 5 * time.Second}
	client.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if r.URL.Scheme+"://"+r.URL.Host == issuer && r.URL.Path == "/authorize" {
			query := r.URL.Query()
			query.Set("test_subject", subject)
			query.Set("test_issuer", issuingAs)
			r.URL.RawQuery = query.Encode()
		}
		return nil
	}
	isolationRequest(t, client, server, "GET", "/login", nil, status)
	return client
}

func isolationAdmit(t *testing.T, server *httptest.Server, client *http.Client, issuer, subject string, status int) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"issuer": issuer, "subject": subject, "reason": "identity verified by operations"})
	if err != nil {
		t.Fatal(err)
	}
	data := isolationRequest(t, client, server, "POST", "/api/v1/ops/members", body, status)
	if status != 200 {
		return ""
	}
	var result struct{ MemberID, Issuer, Subject, MemberState string }
	if err := json.Unmarshal(data, &result); err != nil || result.MemberID == "" ||
		result.Issuer != issuer || result.Subject != subject || result.MemberState != "active" {
		t.Fatalf("bad admission: %s (%v)", data, err)
	}
	return result.MemberID
}

func isolationOpen(t *testing.T, server *httptest.Server, client *http.Client) string {
	t.Helper()
	const path = "/api/v1/workspaces/default"
	before := isolationRequest(t, client, server, "GET", path, nil, 200)
	if !bytes.Contains(before, []byte(`"workspaceState":"uninitialized"`)) {
		t.Fatalf("new identity has a Workspace before Open: %s", before)
	}
	isolationRequest(t, client, server, "POST", path+"/open", nil, 202)
	summary := isolationRequest(t, client, server, "GET", path, nil, 200)
	var result struct{ WorkspaceID, EnvironmentState string }
	if err := json.Unmarshal(summary, &result); err != nil || result.WorkspaceID == "" || result.EnvironmentState != "ready" {
		t.Fatalf("unexpected open result: %s (%v)", summary, err)
	}
	return result.WorkspaceID
}

func isolationAccess(t *testing.T, server *httptest.Server, client *http.Client, workspace string, status int) {
	t.Helper()
	data := isolationRequest(t, client, server, "POST", "/api/v1/workspaces/"+workspace+"/access", nil, status)
	if status != 200 {
		return
	}
	var response struct{ EntryURL string }
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatal(err)
	}
	entry, err := url.Parse(response.EntryURL)
	if err != nil || entry.Scheme != "https" || entry.Host != workspace+".env.test" ||
		entry.Path != "/_bento/entry" || entry.Query().Get("ticket") == "" {
		t.Fatalf("grant points to wrong Workspace: %s (%v)", data, err)
	}
}

func isolationSessionOwner(t *testing.T, db *sql.DB, server *httptest.Server, client *http.Client, member string) {
	t.Helper()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, cookie := range client.Jar.Cookies(target) {
		if cookie.Name != "__Host-bento-session" {
			continue
		}
		if member == "" {
			t.Fatal("rejected identity obtained a session cookie")
		}
		var stored string
		err := db.QueryRow(`SELECT member_id FROM bento_login_sessions WHERE session_id = $1 AND expires_at > now()`,
			fmt.Sprintf("%x", sha256.Sum256([]byte(cookie.Value)))).Scan(&stored)
		if err != nil || stored != member {
			t.Fatalf("session owner: got %q, want %q (%v)", stored, member, err)
		}
		return
	}
	if member != "" {
		t.Fatalf("no session cookie for member %q", member)
	}
}

type isolationProvider struct{ admissionProvider }

func (p *isolationProvider) Inspect(ctx context.Context, allocation environment.Allocation) (environment.Observation, error) {
	observed, err := p.admissionProvider.Inspect(ctx, allocation)
	observed.Volume = "volume-" + allocation.WorkspaceID
	observed.MountedVolume = observed.Volume
	observed.Binding.Instance = "instance-" + allocation.WorkspaceID
	return observed, err
}

func isolationDatabase(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", isolationDatabaseDSN(t, dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func isolationDatabaseDSN(t *testing.T, dsn string) string {
	t.Helper()
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		var err error
		dsn, err = pq.ParseURL(dsn)
		if err != nil {
			t.Fatal(err)
		}
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := "ben09_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	return dsn + " search_path=" + schema
}
