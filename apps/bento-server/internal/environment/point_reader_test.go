package environment

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPointReader(t *testing.T) {
	var hits atomic.Int32
	var redirect atomic.Bool
	var missing atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/ns/pods/app" || r.Method != "GET" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		if mode := missing.Load(); mode > 0 {
			w.WriteHeader(404)
			if mode == 2 {
				fmt.Fprint(w, `{"kind":"Status","reason":"NotFound","code":404}`)
			}
			return
		}
		if redirect.Load() {
			http.Redirect(w, r, "/forbidden", 302)
			return
		}
		if r.Header.Get("Authorization") != "Bearer original" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprintf(w, `{"metadata":{"uid":"pod-%d"}}`, hits.Add(1))
	}))
	defer srv.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	cfg := fmt.Sprintf(`{"apiVersion":"v1","kind":"Config","contexts":[{"name":"sandbox","context":{"namespace":"ns","user":"u","cluster":"c"}}],"clusters":[{"name":"c","cluster":{"server":%q,"certificate-authority-data":%q}}],"users":[{"name":"u","user":{"token":"original"}}]}`, srv.URL, ca)
	k := Kubernetes{Kubeconfig: filepath.Join(t.TempDir(), "config"), Context: "sandbox", Namespace: "ns"}
	k.ShareConcurrentInspections()
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(k.Kubeconfig, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(cfg)
	for i := 1; i <= 2; i++ {
		f, err := k.get(t.Context(), "pod", "app")
		if err != nil || f.Metadata.UID != fmt.Sprintf("pod-%d", i) {
			t.Fatalf("stale observation %v %v", f.Metadata.UID, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := k.get(ctx, "pod", "app"); err == nil {
		t.Fatal("ignored cancellation")
	}
	for _, mode := range []int32{1, 2} {
		missing.Store(mode)
		_, err := k.get(t.Context(), "pod", "app")
		if err == nil || (volumeReadError(err) == ErrStorageUnavailable) != (mode == 2) {
			t.Fatalf("404 classification %d: %v", mode, err)
		}
	}
	missing.Store(0)
	redirect.Store(true)
	if _, err := k.get(t.Context(), "pod", "app"); err == nil {
		t.Fatal("followed redirect")
	}
	redirect.Store(false)
	write(strings.Replace(cfg, "original", "rotated", 1))
	if _, err := k.get(t.Context(), "pod", "app"); err == nil {
		t.Fatal("reused expired credential")
	}
	for _, bad := range []string{strings.Replace(cfg, "https:", "http:", 1), strings.Replace(cfg, "sandbox", "other", 1), strings.Replace(cfg, `"ns"`, `"other"`, 1), strings.Replace(cfg, `"token":`, `"exec":{},"token":`, 1), strings.Replace(cfg, ca, "", 1)} {
		write(bad)
		if k.reader.clientFor(k) != nil {
			t.Fatal("unexpected direct client")
		}
	}
}
