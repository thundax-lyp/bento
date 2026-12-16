package gateway

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Isolated real DSH hosts share one Gateway. The runner supplies disposable
// disks and PostgreSQL. Only the member identities and Ready bindings are fixtures.
func TestSharedCapacity(t *testing.T) {
	prefix := os.Getenv("BENTO_CAPACITY_PREFIX")
	if prefix == "" {
		t.Skip("use ben-file-capacity.mjs --shared")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	db, err := sql.Open("postgres", os.Getenv("BENTO_GATEWAY_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema); err != nil {
		t.Fatal(err)
	}
	bindings := map[string]Binding{}
	g := &Gateway{Store: PostgresStore{DB: db}, Quota: NewConnectionQuota(db, 6, t.Logf), Audit: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Active: func(_ context.Context, id Identity) bool { return id.SessionID == id.MemberID+"-test" },
		Ready: func(_ context.Context, id, workspace string) (Binding, bool) {
			b, ok := bindings[id]
			return b, ok && id == workspace
		}}
	// Count overlapping streams at the shared listener independently of browser timing.
	var mu sync.Mutex
	activeByPath := map[string]map[string]int{}
	overlaps := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/api/session/uploadFileBinary" || path == "/api/workspaceFiles/readBytes" {
			mu.Lock()
			counts := activeByPath[path]
			if counts == nil {
				counts = map[string]int{}
				activeByPath[path] = counts
			}
			counts[r.Host]++
			if len(counts) == 2 {
				overlaps[path]++
			}
			mu.Unlock()
			defer func() {
				mu.Lock()
				defer mu.Unlock()
				counts[r.Host]--
				if counts[r.Host] == 0 {
					delete(counts, r.Host)
				}
			}()
		}
		g.ServeHTTP(w, r)
	}))
	defer srv.Close()
	_, port, _ := strings.Cut(srv.Listener.Addr().String(), ":")
	g.PortalOrigin = "https://portal.capacity.localhost:" + port
	g.Identity = func(r *http.Request) (Identity, bool) {
		id := r.Header.Get("X-Fixture-Member")
		return Identity{id, id + "-test"}, id == "alice" || id == "bob"
	}
	cmd := exec.CommandContext(ctx, "node", "scripts/acceptance/file-capacity/browser.mjs")
	cmd.Dir = "../../../.."
	cmd.Env = os.Environ()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	for _, member := range []string{"alice", "bob"} {
		name := prefix + "-" + member
		host := member + ".capacity.localhost:" + port
		root := os.Getenv("BENTO_DISK_" + member)
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := listener.Addr().String()
		listener.Close()
		_, dshPort, _ := strings.Cut(addr, ":")
		home := t.TempDir()
		base, err := os.ReadFile("../../../../deploy/images/dsh/workspace.patch.yml")
		if err != nil {
			t.Fatal(err)
		}
		module, err := filepath.Abs("../../../../deploy/images/dsh/capacity.mjs")
		if err != nil {
			t.Fatal(err)
		}
		patch := strings.NewReplacer("/workspace", root, "/opt/bento/capacity.mjs", module).Replace(string(base))
		file := filepath.Join(home, "workspace.patch.yml")
		if err = os.WriteFile(file, []byte(patch), 0600); err != nil {
			t.Fatal(err)
		}
		child := exec.CommandContext(ctx, "dsh", "web", "--patch", file, "--no-open", "--host", "127.0.0.1", "--port", dshPort, "--trusted-host", host)
		child.Dir = root
		child.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "DSH_HOME=" + filepath.Join(root, ".dsh"), "DEEPSEEK_API_KEY=fixture", "TMPDIR=" + home}
		stdout, err := child.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		child.Stderr = child.Stdout
		if err = child.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = child.Process.Signal(os.Interrupt)
			timer := time.AfterFunc(4*time.Second, func() { _ = child.Process.Kill() })
			_ = child.Wait()
			timer.Stop()
		}()
		tokens := make(chan string, 1)
		go func() {
			defer close(tokens)
			scanner := bufio.NewScanner(stdout)
			pattern := regexp.MustCompile(`^dsh web: https?://[^ ]+/\?token=([\w-]+)$`)
			for scanner.Scan() {
				if match := pattern.FindStringSubmatch(scanner.Text()); match != nil {
					tokens <- match[1]
					io.Copy(io.Discard, stdout)
					return
				}
			}
		}()
		var token string
		select {
		case token = <-tokens:
		case <-time.After(40 * time.Second):
		}
		if token == "" {
			t.Fatal("DSH did not start", name)
		}
		id := fmt.Sprint(child.Process.Pid)
		binding := Binding{Host: host, InstanceID: id, Version: "1", BackendURL: "http://" + addr, LaunchToken: token}
		cmd.Env = append(cmd.Env, "BENTO_PID_"+member+"="+id)
		bindings[member] = binding
		req := httptest.NewRequest("POST", g.PortalOrigin+"/api/v1/workspaces/"+member+"/access", nil)
		req.SetPathValue("workspaceId", member)
		req.Header.Set("X-Fixture-Member", member)
		req.Header.Set("Origin", g.PortalOrigin)
		reply := httptest.NewRecorder()
		g.Access(reply, req)
		var entry struct{ EntryURL string }
		if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &entry) != nil || entry.EntryURL == "" {
			t.Fatal("access failed", reply.Code)
		}
		cmd.Env = append(cmd.Env, "BENTO_ENTRY_"+member+"="+entry.EntryURL)
		t.Log(member, id, host)
	}
	cmd.Env = append(cmd.Env, fmt.Sprintf("BENTO_GATEWAY_PID=%d", os.Getpid()))
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		active := 0
		g.connections.Range(func(_, _ any) bool { active++; return true })
		var slots int
		if err := db.QueryRow("select count(*) from gateway_connection_slot").Scan(&slots); err != nil {
			t.Fatal(err)
		}
		if slots == 0 && active == 0 {
			mu.Lock()
			defer mu.Unlock()
			t.Log("active requests=0, connection slots=0, overlapping transfers", overlaps)
			if os.Getenv("BENTO_PHASE") == "load" && (overlaps["/api/session/uploadFileBinary"] < 6 || overlaps["/api/workspaceFiles/readBytes"] < 6) {
				t.Fatal("insufficient shared Gateway concurrency")
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("connections did not settle")
}
