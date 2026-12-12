package environment

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type embedRoundTripFunc func(*http.Request) (*http.Response, error)

func (f embedRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestEmbedTransportPinsTargetAndPreservesOriginFence(t *testing.T) {
	const authority = "workspace.env.test"
	const instance = "i128476402386abcdef"
	for _, origin := range []string{"https://" + authority, "https://another.env.test", ""} {
		t.Run(origin, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://"+instance+".embed.invalid/api/session/create", nil)
			request.Host = authority
			request.Header.Set("Origin", origin)
			request.Header.Set("E2B-Sandbox-Id", "other-sandbox")
			request.Header.Set("E2B-Sandbox-Port", "49983")
			request.Header.Set("E2B-Traffic-Access-Token", "browser-supplied")
			transport := EmbedTransport{Port: 3000, ProxyPort: 18302, Transport: embedRoundTripFunc(
				func(out *http.Request) (*http.Response, error) {
					if out.Host != "127.0.0.1:18302" || out.URL.Host != out.Host || out.URL.Path != request.URL.Path ||
						out.Header.Get("E2B-Sandbox-Id") != instance || out.Header.Get("E2B-Sandbox-Port") != "3000" ||
						out.Header.Get("E2B-Traffic-Access-Token") != "" {
						t.Fatal("Embed used an untrusted routing value")
					}
					expected := origin
					if origin == "https://"+authority {
						expected = "http://" + out.Host
					}
					if got := out.Header.Get("Origin"); got != expected {
						t.Fatalf("outbound origin = %q, want %q", got, expected)
					}
					return &http.Response{StatusCode: 200}, nil
				})}
			if _, err := transport.RoundTrip(request); err != nil {
				t.Fatal(err)
			}
			if request.Host != authority || request.Header.Get("Origin") != origin {
				t.Fatal("Embed transport changed the original gateway request")
			}
		})
	}
}
