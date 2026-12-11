package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

var errIdentityKeysUnavailable = errors.New("identity signing keys unavailable")

type verifySignature func(context.Context, string) ([]byte, error)

func (verify verifySignature) VerifySignature(ctx context.Context, token string) ([]byte, error) {
	return verify(ctx, token)
}

type jwksTransport struct{}

func (jwksTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= http.StatusInternalServerError || res.StatusCode == http.StatusTooManyRequests {
		_ = res.Body.Close()
		return nil, fmt.Errorf("signing key endpoint returned HTTP %d", res.StatusCode)
	}
	// Surface interrupted bodies as transport errors. The OIDC key set
	// preserves errors from the HTTP request but flattens body-read errors.
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		return nil, err
	}
	res.Body = io.NopCloser(bytes.NewReader(body))
	return res, nil
}

func newTokenVerifier(ctx context.Context, provider *oidc.Provider, issuer, clientID string, timeout time.Duration) (func(context.Context, string) (*oidc.IDToken, error), error) {
	var metadata struct {
		JWKSURL    string   `json:"jwks_uri"`
		Algorithms []string `json:"id_token_signing_alg_values_supported"`
	}
	if err := provider.Claims(&metadata); err != nil {
		return nil, err
	}
	cfg := &oidc.Config{ClientID: clientID}
	for _, algorithm := range metadata.Algorithms {
		// Match go-oidc's discovery policy for asymmetric signatures.
		switch algorithm {
		case oidc.RS256, oidc.RS384, oidc.RS512, oidc.ES256, oidc.ES384, oidc.ES512,
			oidc.PS256, oidc.PS384, oidc.PS512, oidc.EdDSA:
			cfg.SupportedSigningAlgs = append(cfg.SupportedSigningAlgs, algorithm)
		}
	}
	client := &http.Client{Transport: jwksTransport{}, Timeout: timeout}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(ctx, client), metadata.JWKSURL)
	return func(ctx context.Context, raw string) (*oidc.IDToken, error) {
		var keysUnavailable bool
		// go-oidc formats signature verification errors without wrapping them.
		// Keep the network result within this verification while sharing the key cache.
		keySet := verifySignature(func(ctx context.Context, token string) ([]byte, error) {
			payload, err := keys.VerifySignature(ctx, token)
			var upstream *url.Error
			keysUnavailable = errors.As(err, &upstream) || errors.Is(ctx.Err(), context.DeadlineExceeded)
			return payload, err
		})
		id, err := oidc.NewVerifier(issuer, keySet, cfg).Verify(ctx, raw)
		if keysUnavailable {
			return nil, errIdentityKeysUnavailable
		}
		return id, err
	}, nil
}
