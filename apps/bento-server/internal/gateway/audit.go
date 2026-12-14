package gateway

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"os"
)

const requestIDHeader = "X-Bento-Request-ID"

var auditLog = slog.New(slog.NewJSONHandler(os.Stderr, nil))

type routeAudit struct {
	log *slog.Logger
	id  string
}

func beginAudit(w http.ResponseWriter, logger *slog.Logger, route string) routeAudit {
	if logger == nil {
		logger = auditLog
	}
	id := rand.Text()
	w.Header().Set(requestIDHeader, id)
	return routeAudit{logger.With("request_id", id, "route", route), id}
}

func (a routeAudit) decision(action, reason string) {
	a.log.Info("gateway.decision", "action", action, "reason", reason)
}

func RejectHost(w http.ResponseWriter, r *http.Request) {
	beginAudit(w, nil, "host").decision("deny", "unknown_host")
	http.NotFound(w, r)
}

type auditedTransport struct {
	routeAudit
	next http.RoundTripper
}

// Observe the logical transport boundary, not socket writes or delivery.
// Never include the launch query, request headers or raw transport errors.
func (t auditedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}
	out := r.WithContext(r.Context())
	out.Header = r.Header.Clone()
	out.Header.Set(requestIDHeader, t.id)
	sum := sha256.Sum256([]byte(out.URL.Scheme + "://" + out.URL.Host))
	t.log.Info("gateway.forward", "target_sha256", hex.EncodeToString(sum[:]))
	res, err := next.RoundTrip(out)
	if err != nil || res == nil {
		t.log.Info("gateway.upstream", "outcome", "error")
	} else {
		res.Header.Del(requestIDHeader)
		t.log.Info("gateway.upstream", "outcome", "response", "status", res.StatusCode)
	}
	return res, err
}
