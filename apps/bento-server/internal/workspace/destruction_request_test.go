package workspace

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func TestDestructionRequestHTTP(t *testing.T) {
	db := workspaceTestDB(t)
	if _, err := db.Exec(Schema + `
 INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target)
 VALUES ('alice','alice-work','alice-open','alice-key','v1','original','pod','version','http://pod'),
        ('bob','bob-work','bob-open','bob-key','v1',NULL,NULL,NULL,NULL);`); err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"alice", "bob", "operator"} {
		if _, err := db.Exec(`INSERT INTO bento_login_sessions VALUES ($1,$2,now() + interval '1 hour')`,
			fmt.Sprintf("%x", sha256.Sum256([]byte(member+"-token"))), member); err != nil {
			t.Fatal(err)
		}
	}

	// Use the production cookie and session lookup with seeded test sessions.
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": "http://" + r.Host})
	}))
	defer issuer.Close()
	mux := http.NewServeMux()
	portal := httptest.NewTLSServer(mux)
	defer portal.Close()
	identity, err := auth.New(t.Context(), issuer.URL, "test", "", portal.URL, nil, db, nil)
	if err != nil {
		t.Fatal(err)
	}

	binding := environment.Binding{Instance: "pod", Version: "version", Target: "http://pod", AppURL: "https://alice.example"}
	service := Service{DB: db, Operators: map[string]bool{"operator": true}, Provider: &exitInitialProvider{
		observation: environment.Observation{
			Allocation: environment.Allocation{WorkspaceID: "alice-work", MemberID: "alice", Key: "alice-key", Template: "v1"},
			Binding:    binding, Volume: "original", MountedVolume: "original", DSHReady: true,
		},
	}}
	service.Register(mux, func(r *http.Request) (string, bool) {
		session, ok := identity.FromRequest(r)
		return session.MemberID, ok
	})

	send := func(method, path, member, origin, key, reason string, want int) (string, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, portal.URL+path, strings.NewReader(reason))
		if err != nil {
			t.Fatal(err)
		}
		if member != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: member + "-token"})
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Idempotency-Key", key)
		response, err := portal.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != want {
			t.Fatalf("%s %s as %q: status %d, want %d, body %q, err %v", method, path, member, response.StatusCode, want, body, err)
		}
		return response.Header.Get("Location"), string(body)
	}

	const requests = "/api/v1/workspaces/alice-work/destruction-requests"
	const reason = `{"reason":"retire old data"}`
	_, before := send("GET", "/api/v1/workspaces/default", "alice", "", "", "", 200)
	if !strings.Contains(before, `"environmentState":"ready"`) {
		t.Fatalf("workspace must start ready: %s", before)
	}
	send("POST", requests, "", portal.URL, "key", reason, 401)
	send("POST", requests, "alice", "https://foreign.example", "key", reason, 403)
	send("POST", requests, "bob", portal.URL, "key", reason, 404)
	send("POST", requests, "operator", portal.URL, "key", reason, 404)
	send("POST", requests, "alice", portal.URL, "", reason, 400)
	send("POST", requests, "alice", portal.URL, "key", `{"reason":"valid","applicantId":"bob"}`, 400)

	location, created := send("POST", requests, "alice", portal.URL, "key", reason, 201)
	var stored destructionRequest
	if err := json.Unmarshal([]byte(created), &stored); err != nil ||
		stored.ID == "" || stored.WorkspaceID != "alice-work" || stored.Reason != "retire old data" ||
		stored.Status != "submitted" || stored.CreatedAt.IsZero() || location != requests+"/"+stored.ID {
		t.Fatalf("unexpected created request: %q %s (%v)", location, created, err)
	}
	for _, member := range []string{"alice", "operator"} {
		if _, body := send("GET", location, member, "", "", "", 200); body != created {
			t.Fatalf("read as %s changed the request: %s", member, body)
		}
	}
	if replayLocation, body := send("POST", requests, "alice", portal.URL, "key", reason, 201); replayLocation != location || body != created {
		t.Fatalf("retry changed the request: %s %s", replayLocation, body)
	}
	send("POST", requests, "alice", portal.URL, "key", `{"reason":"changed"}`, 409)
	send("GET", location, "bob", "", "", "", 404)
	send("GET", strings.Replace(location, "alice-work", "bob-work", 1), "alice", "", "", "", 404)
	send("GET", location, "", "", "", "", 401)
	send("POST", "/api/v1/ops/workspaces/alice-work/destroy", "alice", portal.URL, "key", reason, 404)

	var records int
	var applicant, storedReason string
	if err := db.QueryRow(`SELECT count(*), min(applicant_id), min(reason) FROM workspace_destruction_request`).
		Scan(&records, &applicant, &storedReason); err != nil || records != 1 || applicant != "alice" || storedReason != stored.Reason {
		t.Fatalf("unexpected persisted requests: %d %q %q (%v)", records, applicant, storedReason, err)
	}
	if _, after := send("GET", "/api/v1/workspaces/default", "alice", "", "", "", 200); after != before {
		t.Fatalf("workspace changed after registration: %s", after)
	}
	if got, ready := service.Ready(t.Context(), "alice", "alice-work"); !ready || got != binding {
		t.Fatalf("original workspace binding is unavailable: %+v", got)
	}
	if _, err := db.Exec(`INSERT INTO bento_member_revocations (member_id, revoked_at) VALUES ('alice', now())`); err != nil {
		t.Fatal(err)
	}
	send("POST", requests, "alice", portal.URL, "new-key", reason, 401)
	send("GET", location, "alice", "", "", "", 401)
}
