package environment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var ErrBackendUnavailable = errors.New("Workspace provider temporarily unavailable")

// LocalBridge delegates sandbox lifecycle operations over an owner-only Unix socket.
type LocalBridge struct {
	client *http.Client
}

func NewLocalBridge(socket string) LocalBridge {
	dialer := net.Dialer{}
	return LocalBridge{client: &http.Client{
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (p LocalBridge) CloseCapabilities() CloseCapabilities {
	return CloseCapabilities{Release: true}
}

func (p LocalBridge) Ensure(ctx context.Context, a Allocation) error {
	return p.call(ctx, "ensure", a, nil)
}

func (p LocalBridge) Inspect(ctx context.Context, a Allocation) (Observation, error) {
	var observation Observation
	err := p.call(ctx, "inspect", a, &observation)
	if err != nil && !errors.Is(err, ErrBindingMismatch) {
		err = ErrBackendUnavailable
	}
	return observation, err
}

func (p LocalBridge) Stop(ctx context.Context, target StopTarget) (StopState, error) {
	if err := p.call(ctx, "release", target, nil); err != nil {
		return StopPending, err
	}
	return StopReleased, nil
}

func (p LocalBridge) Reopen(ctx context.Context, target ReopenTarget) (Observation, error) {
	var observation Observation
	err := p.call(ctx, "reopen", target, &observation)
	return observation, err
}

func (p LocalBridge) call(ctx context.Context, action string, input, output any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://provider/"+action, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusConflict:
		return ErrBindingMismatch
	case http.StatusNoContent:
		if output == nil {
			return nil
		}
	case http.StatusOK:
		if output != nil {
			return json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(output)
		}
	}
	return errors.New("local provider operation is pending confirmation")
}

// EmbedTransport routes synthetic Embed targets through the loopback client
// proxy. Embed selects header-based routing only for its loopback authority.
type EmbedTransport struct {
	Transport http.RoundTripper
	Port      int
	ProxyPort int
}

func (t EmbedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	instance, embed := strings.CutSuffix(req.URL.Host, ".embed.invalid")
	if !embed {
		return t.Transport.RoundTrip(req)
	}
	if !embedInstance.MatchString(instance) || req.URL.Scheme != "http" {
		return nil, errors.New("invalid local E2B instance target")
	}
	upstream := req.Clone(req.Context())
	proxyPort := t.ProxyPort
	if proxyPort == 0 {
		proxyPort = 3002
	}
	upstream.URL.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(proxyPort))
	upstream.Host = upstream.URL.Host
	// Bento has already checked the browser Origin against the Workspace
	// authority. Translate that one accepted origin for DSH's same-host check.
	if req.Header.Get("Origin") == "https://"+req.Host {
		upstream.Header.Set("Origin", "http://"+upstream.Host)
	}
	upstream.Header.Set("E2B-Sandbox-Id", instance)
	upstream.Header.Set("E2B-Sandbox-Port", strconv.Itoa(t.Port))
	upstream.Header.Del("E2B-Traffic-Access-Token")
	return t.Transport.RoundTrip(upstream)
}

var embedInstance = regexp.MustCompile(`^[a-z0-9]{16,32}$`)
