package server

// Historical PDF extension fixture. Use the pre-migration image and matching
// harness for replay. Native file coverage lives in native_dsh_browser_test.go.

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"testing"
	"time"
)

// TestServeA02PDFLimits serves the real Server entry point with a signed test
// issuer and loopback HTTPS ingress. The browser and Kubernetes observer run
// outside this process.
func TestServeA02PDFLimits(t *testing.T) {
	if os.Getenv("BENTO_A02_SERVE_FIXTURE") != "1" {
		t.Skip("requires the isolated A02 Kubernetes deployment")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp, _, err := admissionIssuerHandler(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	idpSocket, err := net.Listen("tcp", ":18900")
	if err != nil {
		t.Fatal(err)
	}
	issuer := &http.Server{Handler: idp, ReadHeaderTimeout: 5 * time.Second}
	defer issuer.Close()
	failures := make(chan error, 2)
	go func() { failures <- issuer.Serve(idpSocket) }()

	backend := &url.URL{Scheme: "http", Host: "127.0.0.1:18080"}
	tlsSocket, err := net.Listen("tcp", ":18443")
	if err != nil {
		t.Fatal(err)
	}
	portal := &httptest.Server{
		Listener: tlsSocket,
		Config:   &http.Server{Handler: httputil.NewSingleHostReverseProxy(backend), ReadHeaderTimeout: 5 * time.Second},
	}
	portal.StartTLS()
	defer portal.Close()
	go func() { failures <- Run() }()

	select {
	case err := <-failures:
		if err == nil {
			err = errors.New("fixture stopped before browser verification")
		}
		t.Fatal(err)
	case <-t.Context().Done():
	}
}
