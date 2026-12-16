package gateway

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestFileCapacityProxy runs only inside the runner's network-isolated DSH
// container. It exercises ticket exchange and the actual Gateway proxy with
// a fixed test identity and in-memory grants. The runner owns its lifetime.
func TestFileCapacityProxy(t *testing.T) {
	member := os.Getenv("BENTO_CAPACITY_FIXTURE_MEMBER")
	if member != "alice" && member != "bob" {
		t.Skip("run ben-file-capacity.mjs with --gateway")
	}
	token, err := os.ReadFile("/run/bento/launch-token")
	if err != nil {
		t.Fatal(err)
	}
	binding := Binding{Host: "127.0.0.1:8766", InstanceID: member, Version: "1", BackendURL: "http://127.0.0.1:8765", LaunchToken: strings.TrimSpace(string(token))}
	user := Identity{MemberID: member, SessionID: "test"}
	g := &Gateway{Store: &memoryStore{}, Active: func(_ context.Context, id Identity) bool { return id == user }, Ready: func(_ context.Context, id, workspace string) (Binding, bool) {
		return binding, id == member && workspace == member
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /fixture-entry", func(w http.ResponseWriter, r *http.Request) {
		ticket, err := g.Store.put(r.Context(), true, binding.Host, grant{user: user, workspace: member, binding: bindingHash(binding)}, time.Minute)
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		http.Redirect(w, r, entryPath+"?ticket="+ticket, http.StatusFound)
	})
	mux.Handle("/", g)
	server := http.Server{Addr: binding.Host, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	t.Fatal(server.ListenAndServe())
}
