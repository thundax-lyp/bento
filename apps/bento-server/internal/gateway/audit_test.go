package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

type recordingTransport struct {
	calls int
	id    string
	fail  bool
}

func (m *recordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	m.calls++
	m.id = r.Header.Get(requestIDHeader)
	if m.fail {
		return nil, errors.New("private-transport-error")
	}
	h := make(http.Header)
	h.Set(requestIDHeader, "private-response")
	return &http.Response{StatusCode: 200, Body: http.NoBody, Header: h}, nil
}

func TestGatewayAudit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		reason  string
		outcome string
	}{
		{"ready", 200, "binding_verified", "response"},
		{"inactive", 401, "grant_inactive", ""},
		{"not_ready", 401, "grant_inactive", ""},
		{"version_changed", 401, "grant_inactive", ""},
		{"address_changed", 401, "grant_inactive", ""},
		{"temporarily_unavailable", 502, "binding_unavailable", ""},
		{"transport_failure", 502, "binding_verified", "error"},
		{"entry_failure", 502, "binding_verified", "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := Binding{Host: "app.invalid", InstanceID: "private-instance", Version: "1", BackendURL: "http://private.invalid:3000", LaunchToken: "private-launch"}
			st := new(memoryStore)
			entry := tc.name == "entry_failure"
			key, err := st.put(t.Context(), entry, b.Host, grant{user: Identity{MemberID: "private-member"}, workspace: "private-workspace", binding: bindingHash(b)}, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			switch tc.name {
			case "version_changed":
				b.Version = "2"
			case "address_changed":
				b.BackendURL = "http://replacement.invalid:3000"
			}
			var log bytes.Buffer
			m := &recordingTransport{fail: tc.outcome == "error"}
			g := Gateway{Store: st, Transport: m, Audit: slog.New(slog.NewJSONHandler(&log, nil)),
				Active: func(context.Context, Identity) bool { return tc.name != "inactive" },
				BindingStatus: func(context.Context, string, string) (Binding, bool, bool) {
					return b, tc.name != "not_ready", tc.name == "temporarily_unavailable"
				}}
			path := "/?private-query"
			if entry {
				path = entryPath + "?ticket=" + key
			}
			r := httptest.NewRequest("GET", path, nil)
			r.Host = b.Host
			r.Header.Set(requestIDHeader, "private-request")
			if !entry {
				r.AddCookie(&http.Cookie{Name: sessionCookie, Value: key})
			}
			w := httptest.NewRecorder()
			g.ServeHTTP(w, r)
			id := w.Header().Get(requestIDHeader)
			if w.Code != tc.status || id == "" || id == "private-request" || len(w.Header().Values(requestIDHeader)) != 1 {
				t.Fatalf("status=%d or incorrect request ID", w.Code)
			}
			if strings.Contains(log.String(), "private") || strings.Contains(log.String(), key) {
				t.Fatal("sensitive data logged")
			}
			var events []map[string]any
			for _, line := range bytes.Split(bytes.TrimSpace(log.Bytes()), []byte("\n")) {
				var event map[string]any
				if err := json.Unmarshal(line, &event); err != nil {
					t.Fatal(err)
				}
				if event["request_id"] != id {
					t.Fatal("request ID mismatch")
				}
				events = append(events, event)
			}
			if events[0]["msg"] != "gateway.decision" || events[0]["reason"] != tc.reason {
				t.Fatal(events)
			}
			if tc.outcome == "" {
				if len(events) != 1 || events[0]["action"] != "deny" || m.calls != 0 {
					t.Fatal(events)
				}
				return
			}
			if len(events) != 3 || events[0]["action"] != "allow" || m.calls != 1 || m.id != id {
				t.Fatal(events)
			}
			if events[1]["msg"] != "gateway.forward" || events[1]["target_sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte(b.BackendURL))) || events[2]["msg"] != "gateway.upstream" || events[2]["outcome"] != tc.outcome {
				t.Fatal(events)
			}
		})
	}
}

// Exercise the same binding through a real HTTP transport, including the
// response header returned by a backend that also sets its own request ID.
func TestGatewayAuditRecovery(t *testing.T) {
	seen := make(chan string, 3)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get(requestIDHeader)
		w.Header().Set(requestIDHeader, "backend")
		if r.URL.Path == "/busy" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer upstream.Close()
	b := Binding{Host: "app.invalid", BackendURL: upstream.URL}
	store := new(memoryStore)
	g := Gateway{Store: store, Active: func(context.Context, Identity) bool { return true }, Ready: func(context.Context, string, string) (Binding, bool) { return b, true }}
	ids := map[string]bool{}
	for _, step := range []struct {
		path   string
		status int
	}{{"/", 200}, {"/busy", 503}, {"/", 200}} {
		key, err := store.put(t.Context(), false, b.Host, grant{user: Identity{MemberID: "sample"}, workspace: "sample", binding: bindingHash(b)}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", step.path, nil)
		req.Host = b.Host
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: key})
		w := httptest.NewRecorder()
		g.ServeHTTP(w, req)
		id := w.Header().Get(requestIDHeader)
		if w.Code != step.status || id == "" || ids[id] || len(seen) != 1 || <-seen != id || len(w.Header().Values(requestIDHeader)) != 1 {
			t.Fatalf("status %d or request correlation mismatch", w.Code)
		}
		ids[id] = true
	}
}

// scopeFixture models only the host partition of a grant lookup. It contains
// no login state or credentials. The request marker has no lookup semantics.
type scopeFixture struct {
	grantStore
	byHost  map[string]grant
	lookups int
}

func (s *scopeFixture) get(_ context.Context, _ bool, host, _ string) (grant, error) {
	s.lookups++
	v, ok := s.byHost[host]
	if !ok {
		return grant{}, sql.ErrNoRows
	}
	return v, nil
}

func TestGatewayEnvironmentScope(t *testing.T) {
	const owner = "one.apps.invalid"
	binding := Binding{Host: owner, BackendURL: "http://backend.invalid:3000"}
	for _, tc := range []struct {
		name, host            string
		wantStatus, wantCalls int
	}{
		{"matching_environment", owner, http.StatusOK, 1},
		{"different_environment", "two.apps.invalid", http.StatusUnauthorized, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &scopeFixture{byHost: map[string]grant{
				owner: {workspace: "one", binding: bindingHash(binding), expires: time.Now().Add(time.Minute)},
			}}
			transport := new(recordingTransport)
			lookups := 0
			g := Gateway{Store: store, Transport: transport,
				Active: func(context.Context, Identity) bool { return true },
				Ready: func(_ context.Context, _, workspace string) (Binding, bool) {
					lookups++
					return binding, workspace == "one"
				}}
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = tc.host
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "fixture-marker"})
			w := httptest.NewRecorder()
			g.ServeHTTP(w, req)
			t.Logf("status=%d scope_lookups=%d binding_lookups=%d transport_calls=%d", w.Code, store.lookups, lookups, transport.calls)
			if w.Code != tc.wantStatus || store.lookups != 1 || lookups != tc.wantCalls || transport.calls != tc.wantCalls || w.Header().Get(requestIDHeader) == "" {
				t.Fatal("unexpected environment routing result")
			}
		})
	}
}

func TestGatewayAuditEarlyHints(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
	}{{"final_response", 200}, {"transport_error", 502}} {
		t.Run(tc.name, func(t *testing.T) {
			ids := make(chan string, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ids <- r.Header.Get(requestIDHeader)
				w.WriteHeader(http.StatusEarlyHints)
				if tc.status == 502 {
					panic(http.ErrAbortHandler)
				}
				w.Header().Set(requestIDHeader, "backend")
				w.WriteHeader(http.StatusOK)
			}))
			defer upstream.Close()
			b := Binding{Host: "app.invalid", BackendURL: upstream.URL}
			store := new(memoryStore)
			g := Gateway{Store: store, Active: func(context.Context, Identity) bool { return true }, Ready: func(context.Context, string, string) (Binding, bool) { return b, true }}
			server := httptest.NewServer(&g)
			defer server.Close()
			key, err := store.put(t.Context(), false, b.Host, grant{user: Identity{MemberID: "sample"}, workspace: "sample", binding: bindingHash(b)}, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = b.Host
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: key})
			gotHint := false
			trace := &httptrace.ClientTrace{Got1xxResponse: func(code int, _ textproto.MIMEHeader) error { gotHint = code == http.StatusEarlyHints; return nil }}
			res, err := server.Client().Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if !gotHint || res.StatusCode != tc.status || len(ids) != 1 {
				t.Fatalf("hint=%t status=%d calls=%d", gotHint, res.StatusCode, len(ids))
			}
			id := <-ids
			if id == "" || res.Header.Get(requestIDHeader) != id || len(res.Header.Values(requestIDHeader)) != 1 {
				t.Fatal("final response lost the gateway request ID")
			}
		})
	}
}
