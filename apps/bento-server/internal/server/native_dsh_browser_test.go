package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	nativeDSHPrompt    = "Return the BEN-03-01 acceptance response."
	nativeDSHReply     = "BENTO_NATIVE_DSH_REPLY"
	nativeDSHWorkspace = "ben-03-01-ready"
)

func TestReadyWorkspaceNativeDSHBrowser(t *testing.T) {
	image := os.Getenv("BENTO_TEST_DSH_IMAGE")
	module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	if image == "" || module == "" {
		t.Skip("set BENTO_TEST_DSH_IMAGE and BENTO_TEST_PLAYWRIGHT_MODULE")
	}
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dsn = isolationDatabaseDSN(t, dsn)

	var promptRequests atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/messages") {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.Contains(string(body), nativeDSHPrompt) {
			promptRequests.Add(1)
		}
		serveNativeDSHModel(w)
	}))
	defer model.Close()
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	_, port, _ := strings.Cut(portal.Listener.Addr().String(), ":")
	domain := "native.localhost:" + port
	host := nativeDSHWorkspace + "." + domain
	volumeID, err := exec.CommandContext(ctx, "docker", "volume", "create").Output()
	if err != nil {
		t.Fatal(err)
	}
	volume := strings.TrimSpace(string(volumeID))
	t.Cleanup(func() {
		if err := exec.Command("docker", "volume", "rm", volume).Run(); err != nil {
			t.Error(err)
		}
	})
	target, token, container := startNativeDSH(t, ctx, image, model.URL, host, volume)

	type requestEvidence struct {
		host, path, upgrade string
	}
	var mu sync.Mutex
	var requests []requestEvidence
	proxy := httputil.NewSingleHostReverseProxy(target)
	// Chromium may discard the background upload response before Playwright can
	// read it. Inspect the real receipt in the fixture and forward it unchanged.
	type uploadResult struct {
		OK    bool
		Value struct {
			ReceiptID string
			File      struct {
				Name, AttachmentID string
				Bytes              int
			}
		}
	}
	receipts := make(map[string]uploadResult)
	proxy.ModifyResponse = func(res *http.Response) error {
		if res.Request.URL.Path != "/api/session/uploadFileBinary" {
			return nil
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if err != nil {
			return err
		}
		res.Body = io.NopCloser(bytes.NewReader(raw))
		if res.Header.Get("Content-Encoding") == "gzip" {
			reader, err := gzip.NewReader(bytes.NewReader(raw))
			if err != nil {
				return err
			}
			defer reader.Close()
			raw, err = io.ReadAll(io.LimitReader(reader, 1<<20))
			if err != nil {
				return err
			}
		}
		var result uploadResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return err
		}
		mu.Lock()
		receipts[res.Request.URL.Query().Get("name")] = result
		mu.Unlock()
		return nil
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, requestEvidence{r.Host, r.URL.Path, r.Header.Get("Upgrade")})
		mu.Unlock()
		proxy.ServeHTTP(w, r)
	}))
	defer upstream.Close()

	issuer := admissionIssuer(t)
	defer issuer.Close()
	origin := "https://portal." + domain
	cfg := loginReplicaConfig{AppDomain: domain, DSN: dsn, Origin: origin, Issuer: issuer.URL, Target: upstream.URL, LaunchToken: token}
	replicas := [2]http.Handler{startLoginReplica(t, ctx, cfg), startLoginReplica(t, ctx, cfg)}
	balanced := roundRobinReplicas(replicas)
	portal.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Force the normal native navigation and upgrade through distinct replicas.
		if r.Host == host {
			index := 0
			if r.URL.Path == "/_bento/entry" || strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
				index = 1
			}
			w.Header().Set("X-Test-Replica", fmt.Sprint(index))
			replicas[index].ServeHTTP(w, r)
			return
		}
		balanced.ServeHTTP(w, r)
	})
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal("open isolated database")
	}
	defer db.Close()
	// Pre-create a ready binding so the browser exercises the normal ready entry.
	_, err = db.ExecContext(ctx, `
		INSERT INTO default_workspace
		  (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target)
		VALUES ($1, $2, 'native-ready', 'native-ready', 'test', $3, $4, '1', $5)`,
		loginFixtureMember, nativeDSHWorkspace, "volume-"+nativeDSHWorkspace, "instance-"+nativeDSHWorkspace, upstream.URL)
	if err != nil {
		t.Fatal("seed ready Workspace:", err)
	}
	portal.StartTLS()

	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-03-01-native-dsh.mjs",
		module, origin, issuer.URL, nativeDSHPrompt, nativeDSHReply)
	output, err := cmd.CombinedOutput()
	t.Logf("%s", output)
	if err != nil {
		t.Fatal(err)
	}

	if promptRequests.Load() == 0 {
		t.Fatal("streaming model fixture did not receive the browser prompt")
	}
	var count int
	err = db.QueryRowContext(ctx, "SELECT count(*) FROM default_workspace").Scan(&count)
	if err != nil || count != 1 {
		t.Fatal("expected one Workspace after the conversation")
	}

	if err := exec.CommandContext(ctx, "docker", "stop", container).Run(); err != nil {
		t.Fatal(err)
	}
	// Read the same volume from a new container, without starting a second writer.
	hashes, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none", "-v", volume+":/workspace:ro", "--entrypoint", "sh", image, "-ec",
		"cd /workspace && test ! -e large.bin && sha256sum .dsh/attachments/v1/files/*/*/* report.pdf notes.txt data.bin README").Output()
	if err != nil {
		t.Fatal("remount Workspace:", err)
	}
	mu.Lock()
	defer mu.Unlock()
	stored := string(hashes)
	for name, body := range map[string][]byte{
		"report.pdf": []byte("%PDF-1.4\n%%EOF\n"),
		"notes.txt":  []byte("Bento 原生附件\n"),
		"data.bin":   {0, 255, 16, 127},
		"README":     []byte("extensionless"),
		"large.bin":  make([]byte, (32<<20)+1),
	} {
		hash := fmt.Sprintf("%x", sha256.Sum256(body))
		path := fmt.Sprintf(".dsh/attachments/v1/files/%s/%s/%s", hash[:2], hash, name)
		if !strings.Contains(stored, hash+"  "+path+"\n") {
			t.Errorf("missing or damaged attachment for %s", name)
		}
		if name != "large.bin" {
			original := sha256.Sum256([]byte("native-download:" + name))
			if !strings.Contains(stored, fmt.Sprintf("%x  %s\n", original, name)) {
				t.Errorf("original file changed for %s", name)
			}
		}
		result := receipts[name]
		file := result.Value.File
		if !result.OK || result.Value.ReceiptID == "" || file.Name != name || file.Bytes != len(body) || file.AttachmentID != "sha256:"+hash {
			t.Errorf("missing or incorrect native receipt for %s", name)
		}
	}
	var documents, upgrades int
	for _, r := range requests {
		if strings.HasPrefix(r.path, "/api/bento/workspace-pdf") {
			t.Fatal("obsolete extension request")
		}
		if r.host != host {
			t.Fatal("DSH request did not reach the bound host")
		}
		if r.path == "/" {
			documents++
		}
		if r.path == "/api/remote.mux" && strings.EqualFold(r.upgrade, "websocket") {
			upgrades++
		}
	}
	if documents < 2 || upgrades == 0 {
		t.Fatal("bound native upstream did not receive document and mux requests")
	}
	t.Log("One ready Workspace and one native DSH backend served HTTP and WebSocket")
}

func startNativeDSH(t *testing.T, ctx context.Context, image, modelURL, host, volume string) (*url.URL, string, string) {
	t.Helper()
	model := strings.Replace(modelURL, "127.0.0.1", "host.docker.internal", 1)
	output, err := exec.CommandContext(ctx, "docker", "run", "--detach", "--pull=never",
		"-p", "127.0.0.1::8765", "-v", volume+":/workspace",
		"-e", "DSH_HOME=/workspace/.dsh",
		"-e", "BENTO_DSH_PORT=8765", "-e", "BENTO_DSH_AUTHORITY="+host,
		"-e", "DEEPSEEK_API_KEY=fixture", "-e", "BENTO_TEST_MODEL_URL="+model,
		"--entrypoint", "sh", image, "-c", `set -eu
export BENTO_DSH_HOST="$(hostname -i)"
mkdir -p "$DSH_HOME/profiles/web"
# Independent download fixtures. Session attachments are not Workspace saves.
test ! -e /opt/bento/node_modules/bento-workspace-pdf
truncate -s 33554432 /workspace/boundary.bin
truncate -s 33554433 /workspace/over.bin
for file in report.pdf notes.txt data.bin README; do
    printf 'native-download:%s' "$file" > "/workspace/$file"
done
printf '%s\n' "- id: llm-deepseek" "  config:" "    baseURL: $BENTO_TEST_MODEL_URL" > "$DSH_HOME/profiles/web/cordis.patch.yml"
exec node /opt/bento/start.mjs`).Output()
	if err != nil {
		t.Fatal("start isolated native DSH container:", err)
	}
	id := strings.TrimSpace(string(output))
	t.Cleanup(func() {
		if err := exec.Command("docker", "rm", "-f", id).Run(); err != nil {
			t.Error("remove isolated native DSH container:", err)
		}
	})
	port, err := exec.CommandContext(ctx, "docker", "port", id, "8765/tcp").Output()
	if err != nil {
		t.Fatal("resolve native DSH port:", err)
	}
	readyCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		token, err := exec.CommandContext(readyCtx, "docker", "exec", id, "cat", "/run/bento/launch-token").Output()
		if err == nil && len(token) > 0 {
			return &url.URL{Scheme: "http", Host: strings.TrimSpace(string(port))}, strings.TrimSpace(string(token)), id
		}
		select {
		case <-ticker.C:
		case <-readyCtx.Done():
			t.Fatal("native DSH did not become ready")
		}
	}
}

func serveNativeDSHModel(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	events := []struct{ name, data string }{
		{"message_start", `{"type":"message_start","message":{"id":"msg_fixture","type":"message","role":"assistant","model":"fixture","content":[],"stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}`},
		{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + nativeDSHReply + `"}}`},
		{"content_block_stop", `{"type":"content_block_stop","index":0}`},
		{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":4}}`},
		{"message_stop", `{"type":"message_stop"}`},
	}
	for _, event := range events {
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.name, event.data)
		w.(http.Flusher).Flush()
	}
}
