package server

import (
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHostRouter(t *testing.T) {
	portal := http.NewServeMux()
	portal.HandleFunc("GET /login", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("portal")) })
	proxy := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("environment")) })
	handler := hostRouter("portal.example.test", "workspace.example.test", portal, proxy)
	for addr, want := range map[string]string{
		"portal.example.test/login": "portal", "workspace-1.workspace.example.test/_bento/entry": "environment",
		"workspace-1.workspace.example.test/login": "environment", "portal.example.test/_bento/entry": "",
		"workspace.example.test/login": "", "a.b.workspace.example.test/login": "", "a.workspace.example.test.evil.test/login": "",
	} {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "https://"+addr, nil))
		if want == "" && out.Code == http.StatusNotFound {
			continue
		}
		if want == "" || out.Code != http.StatusOK || strings.TrimSpace(out.Body.String()) != want {
			t.Errorf("%s returned %d %q", addr, out.Code, out.Body.String())
		}
	}
}

func testKubernetesConfig(k environment.Kubernetes) config.Kubernetes {
	return config.Kubernetes{
		Kubeconfig: k.Kubeconfig, Context: k.Context, Namespace: k.Namespace,
		Template: k.Template, Image: k.Image, RuntimeClass: k.RuntimeClass,
		StorageClass: k.StorageClass, Capacity: k.Capacity, AppDomain: k.AppDomain,
		AccessMode: k.AccessMode, Port: k.Port, PDFMaxBytes: k.PDFMaxBytes,
		PDFWorkspaceQuotaBytes: k.PDFWorkspaceQuotaBytes,
	}
}
