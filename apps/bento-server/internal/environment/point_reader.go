package environment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

// Reuse the TLS transport, never a Kubernetes observation. Other kubeconfig
// formats (including exec credentials and proxy settings) stay with kubectl.
type pointReader struct {
	mu                 sync.Mutex
	digest             [32]byte
	context, namespace string
	client             *pointClient
}

type pointClient struct {
	http          *http.Client
	server, token string
}

func (r *pointReader) clientFor(k Kubernetes) *pointClient {
	if k.Context == "" || k.Namespace == "" {
		return nil
	}
	data, err := os.ReadFile(k.Kubeconfig)
	if err != nil {
		return nil
	}
	digest := sha256.Sum256(data)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.digest != digest || r.context != k.Context || r.namespace != k.Namespace {
		if r.client != nil {
			r.client.http.CloseIdleConnections()
		}
		r.client = parsePointClient(data, k.Context, k.Namespace)
		r.digest, r.context, r.namespace = digest, k.Context, k.Namespace
	}
	return r.client
}

func parsePointClient(data []byte, contextName, namespace string) *pointClient {
	var cfg struct {
		APIVersion, Kind string
		Current          string `json:"current-context"`
		Clusters         []struct {
			Name    string
			Cluster struct {
				Server     string
				ServerName string `json:"tls-server-name"`
				CA         []byte `json:"certificate-authority-data"`
			}
		}
		Users []struct {
			Name string
			User struct{ Token string }
		}
		Contexts []struct {
			Name    string
			Context struct{ Cluster, User, Namespace string }
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if !json.Valid(data) || dec.Decode(&cfg) != nil || cfg.APIVersion != "v1" || cfg.Kind != "Config" || len(cfg.Clusters) != 1 || len(cfg.Users) != 1 || len(cfg.Contexts) != 1 {
		return nil
	}
	c, u, x := cfg.Clusters[0], cfg.Users[0], cfg.Contexts[0]
	if x.Name != contextName || x.Context.Namespace != namespace || x.Context.User != u.Name || x.Context.Cluster != c.Name || u.Name == "" || c.Name == "" || u.User.Token == "" {
		return nil
	}
	server, err := url.Parse(c.Cluster.Server)
	if err != nil || server.Scheme != "https" || server.Hostname() == "" || server.User != nil || server.Path != "" || server.RawQuery != "" || server.Fragment != "" || server.ForceQuery {
		return nil
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(c.Cluster.CA) {
		return nil
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: c.Cluster.ServerName, MinVersion: tls.VersionTLS12}, ForceAttemptHTTP2: true, IdleConnTimeout: 90 * time.Second}
	return &pointClient{server: server.String(), token: u.User.Token, http: &http.Client{Timeout: kubernetesRequestTimeout, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

var errPointNotFound = errors.New("Kubernetes object not found")

func (c *pointClient) get(ctx context.Context, path string) (fields, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.server+path, nil)
	if err != nil {
		return fields{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.http.Do(req)
	if err != nil {
		return fields{}, err
	}
	defer res.Body.Close()
	// A proxy's generic 404 is not evidence that a volume disappeared.
	if res.StatusCode == http.StatusNotFound {
		var status struct {
			Kind, Reason string
			Code         int
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&status); err == nil && status.Kind == "Status" && status.Reason == "NotFound" && status.Code == 404 {
			return fields{}, errPointNotFound
		}
	}
	if res.StatusCode != http.StatusOK {
		return fields{}, fmt.Errorf("Kubernetes point read: HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if err != nil {
		return fields{}, err
	}
	if len(data) > 8<<20 {
		return fields{}, errors.New("oversized Kubernetes object")
	}
	var f fields
	err = json.Unmarshal(data, &f)
	return f, err
}
