package testfixture

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// DeleteFaultProxy drops the first request locally and drops the response to
// the second after the real API accepts it using the original caller identity.
func DeleteFaultProxy(t *testing.T, scopedConfig, namespace, claim, volume string) (string, *atomic.Int32) {
	t.Helper()
	data, err := os.ReadFile(scopedConfig)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Clusters []struct {
			Name    string
			Cluster map[string]any
		}
		Contexts, Users []map[string]any
		CurrentContext  string `json:"current-context"`
	}
	if err := json.Unmarshal(data, &config); err != nil || len(config.Clusters) != 1 {
		t.Fatal("invalid scoped fixture config")
	}
	cluster := config.Clusters[0].Cluster
	endpoint, _ := cluster["server"].(string)
	caData, _ := cluster["certificate-authority-data"].(string)
	ca, err := base64.StdEncoding.DecodeString(caData)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) || !strings.HasPrefix(endpoint, "https://127.0.0.1:") {
		t.Fatal("scoped fixture API must use trusted loopback TLS")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	t.Cleanup(transport.CloseIdleConnections)
	claimUID, _, _ := strings.Cut(volume, "/")
	wantPath := "/api/v1/namespaces/" + namespace + "/persistentvolumeclaims/" + claim
	var submissions atomic.Int32
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != wantPath || r.Header.Get("Authorization") == "" {
			t.Error("fault proxy received a request outside its test claim")
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
		var options struct {
			Preconditions struct{ UID, ResourceVersion string }
		}
		if err != nil || json.Unmarshal(body, &options) != nil ||
			options.Preconditions.UID != claimUID || options.Preconditions.ResourceVersion == "" {
			t.Error("DELETE did not carry the original UID and resource version preconditions")
			http.Error(w, "unexpected DELETE options", http.StatusBadRequest)
			return
		}
		switch submissions.Add(1) {
		case 1:
			panic(http.ErrAbortHandler)
		case 2:
			forward, err := http.NewRequestWithContext(r.Context(), r.Method, endpoint+wantPath, bytes.NewReader(body))
			if err != nil {
				t.Error("could not construct fixture DELETE")
				http.Error(w, "invalid fixture request", http.StatusBadRequest)
				return
			}
			forward.Header.Set("Authorization", r.Header.Get("Authorization"))
			forward.Header.Set("Content-Type", r.Header.Get("Content-Type"))
			response, err := transport.RoundTrip(forward)
			if err != nil {
				t.Errorf("fixture API did not receive DELETE: %v", err)
				http.Error(w, "upstream error", http.StatusBadGateway)
				return
			}
			defer response.Body.Close()
			if response.StatusCode < 200 || response.StatusCode >= 300 {
				t.Errorf("fixture API did not accept DELETE: %d", response.StatusCode)
				w.WriteHeader(response.StatusCode)
				return
			}
			panic(http.ErrAbortHandler)
		default:
			t.Error("the fixture received an unexpected additional DELETE")
			http.Error(w, "unexpected retry", http.StatusConflict)
		}
	}))
	t.Cleanup(proxy.Close)
	// Trust the fixture proxy explicitly while retaining the delete-only token.
	proxyCA := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: proxy.Certificate().Raw}))
	out, err := json.Marshal(map[string]any{
		"apiVersion": "v1", "kind": "Config", "current-context": config.CurrentContext,
		"contexts": config.Contexts, "users": config.Users,
		"clusters": []map[string]any{{"name": config.Clusters[0].Name, "cluster": map[string]any{
			"server": proxy.URL, "certificate-authority-data": proxyCA,
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "destruction-fault-config")
	if err := os.WriteFile(path, out, 0600); err != nil {
		t.Fatal(err)
	}
	return path, &submissions
}
