package gateway

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

const lockMemberSlots = "SELECT pg_advisory_xact_lock(117467771, hashtext($1))"

type slotKind string

const (
	connectionSlot slotKind = "connection"
	uploadSlot     slotKind = "upload"
	downloadSlot   slotKind = "download"
)

type slotLimitError slotKind

func (e slotLimitError) Error() string {
	return "member " + string(e) + " limit reached"
}

var errQuotaUnavailable = errors.New("connection quota unavailable")

// ConnectionQuota uses durable slots so database or Gateway disconnection
// cannot free capacity while the upstream connection may still be alive.
type ConnectionQuota struct {
	Timeouts config.Timing
	db       *sql.DB
	limit    int
	ownerID  string
	report   func(string, ...any)
	closed   sync.Map // slot ID to member ID, for slots safe to remove.
}

func NewConnectionQuota(db *sql.DB, limit int, report func(string, ...any)) *ConnectionQuota {
	return &ConnectionQuota{db: db, limit: limit, ownerID: rand.Text(), report: report}
}

func (q *ConnectionQuota) OwnerID() string { return q.ownerID }

func (q *ConnectionQuota) acquire(ctx context.Context, member string, kind slotKind) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, q.Timeouts.Get(config.GatewayQuotaQuery))
	defer cancel()
	tx, err := q.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return "", errQuotaUnavailable
	}
	defer tx.Rollback()
	// The lock and count are separate statements so the count sees the
	// preceding holder's commit under READ COMMITTED.
	if _, err := tx.ExecContext(ctx, lockMemberSlots, member); err != nil {
		return "", errQuotaUnavailable
	}
	limit := q.limit
	switch kind {
	case uploadSlot:
		limit = 1
	case downloadSlot:
		limit = 2
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM gateway_connection_slot WHERE member_id = $1 AND kind = $2", member, kind).Scan(&count); err != nil {
		return "", errQuotaUnavailable
	}
	if count >= limit {
		return "", slotLimitError(kind)
	}
	id := rand.Text()
	if _, err := tx.ExecContext(ctx, "INSERT INTO gateway_connection_slot (slot_id, member_id, owner_id, kind) VALUES ($1, $2, $3, $4)", id, member, q.ownerID, kind); err != nil {
		return "", errQuotaUnavailable
	}
	if err := tx.Commit(); err != nil {
		// The commit may have succeeded. No stream can start with this ID.
		q.closed.Store(id, member)
		return "", errQuotaUnavailable
	}
	return id, nil
}

func (q *ConnectionQuota) release(ctx context.Context, id, member string) {
	ctx, cancel := context.WithTimeout(ctx, q.Timeouts.Get(config.GatewayQuotaQuery))
	defer cancel()
	if err := q.deleteSlot(ctx, id, member); err != nil {
		q.report("release Gateway connection slot %s for owner %s: %v", id, q.ownerID, err)
		return
	}
	q.closed.Delete(id)
}

func (q *ConnectionQuota) deleteSlot(ctx context.Context, id, member string) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Also wait for any acquisition whose commit result was lost.
	if _, err := tx.ExecContext(ctx, lockMemberSlots, member); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM gateway_connection_slot WHERE slot_id = $1 AND owner_id = $2", id, q.ownerID); err != nil {
		return err
	}
	return tx.Commit()
}

func (q *ConnectionQuota) retryReleases(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, q.Timeouts.Get(config.GatewayQuotaQuery))
	defer cancel()
	q.closed.Range(func(id, member any) bool {
		q.release(ctx, id.(string), member.(string))
		return ctx.Err() == nil
	})
}

type streamReservation struct {
	quota  *ConnectionQuota
	id     string
	member string
	body   *streamBody
}

func (s *streamReservation) reserve(ctx context.Context, member string, kind slotKind) error {
	var err error
	s.member = member
	s.id, err = s.quota.acquire(ctx, member, kind)
	return err
}

func (s *streamReservation) observe(ctx context.Context, member string, res *http.Response) error {
	if s.quota == nil {
		return nil
	}
	if s.id == "" && (res.StatusCode == http.StatusSwitchingProtocols || eventStream(res.Header.Get("Content-Type"))) {
		if err := s.reserve(ctx, member, connectionSlot); err != nil {
			return err
		}
	}
	if s.id == "" {
		return nil
	}
	s.body = &streamBody{ReadCloser: res.Body}
	if upstream, ok := res.Body.(io.ReadWriteCloser); ok {
		res.Body = &upgradedBody{streamBody: s.body, Writer: upstream}
	} else {
		res.Body = s.body
	}
	return nil
}

func (s *streamReservation) finish() {
	if s.id == "" {
		return
	}
	// ReverseProxy can close a switched connection in another goroutine.
	// Wait for that Close or close it here before returning the slot.
	if s.body != nil && s.body.Close() != nil {
		s.quota.report("Gateway owner %s could not confirm close of slot %s", s.quota.ownerID, s.id)
		return
	}
	s.quota.closed.Store(s.id, s.member)
	s.quota.release(context.Background(), s.id, s.member)
}

type streamBody struct {
	io.ReadCloser
	once sync.Once
	err  error
}

func (b *streamBody) Close() error {
	b.once.Do(func() { b.err = b.ReadCloser.Close() })
	return b.err
}

type upgradedBody struct {
	*streamBody
	io.Writer
}

func eventStream(contentType string) bool {
	kind, _, err := mime.ParseMediaType(contentType)
	return err == nil && kind == "text/event-stream"
}

func acceptsEventStream(values []string) bool {
	for _, value := range values {
		for _, accept := range strings.Split(value, ",") {
			if eventStream(accept) {
				return true
			}
		}
	}
	return false
}

// Classify the native DSH transfer endpoints before forwarding. Keep the
// independent long-connection budget for upgrades and event streams.
func requestSlot(r *http.Request) slotKind {
	if r.Method == http.MethodPost {
		switch path.Clean(r.URL.Path) {
		case "/api/session/uploadFileBinary":
			return uploadSlot
		case "/api/workspaceFiles/readBytes":
			return downloadSlot
		}
	}
	if r.Header.Get("Upgrade") != "" || acceptsEventStream(r.Header.Values("Accept")) {
		return connectionSlot
	}
	return ""
}

func quotaError(err error) bool {
	var limit slotLimitError
	return errors.As(err, &limit) || errors.Is(err, errQuotaUnavailable)
}

func writeProxyError(w http.ResponseWriter, _ *http.Request, err error) {
	if !quotaError(err) {
		writeUpstreamUnavailable(w)
		return
	}
	var limit slotLimitError
	errors.As(err, &limit)
	status, code := http.StatusTooManyRequests, "member_"+string(limit)+"_limit"
	if errors.Is(err, errQuotaUnavailable) {
		status, code = http.StatusServiceUnavailable, "connection_quota_unavailable"
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": code})
}
