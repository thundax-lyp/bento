package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

const Schema = `
CREATE TABLE IF NOT EXISTS gateway_grant (
    key_hash bytea PRIMARY KEY,
    ticket boolean NOT NULL,
    host text NOT NULL,
    member_id text NOT NULL,
    session_id text NOT NULL,
    workspace_id text NOT NULL,
    binding_hash bytea NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS gateway_grant_expiry ON gateway_grant (expires_at);
CREATE TABLE IF NOT EXISTS gateway_connection_slot (
    slot_id text PRIMARY KEY,
    member_id text NOT NULL,
    owner_id text NOT NULL,
    opened_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
ALTER TABLE gateway_connection_slot ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'connection';
CREATE INDEX IF NOT EXISTS gateway_connection_slot_member_kind ON gateway_connection_slot (member_id, kind);
CREATE INDEX IF NOT EXISTS gateway_connection_slot_owner ON gateway_connection_slot (owner_id);
`

type grant struct {
	user      Identity
	workspace string
	binding   []byte
	expires   time.Time
}

func bindingHash(binding Binding) []byte {
	encoded, _ := json.Marshal(binding) // Binding contains only strings.
	hash := sha256.Sum256(encoded)
	return hash[:]
}

type grantStore interface {
	put(ctx context.Context, ticket bool, host string, value grant, ttl time.Duration) (string, error)
	get(ctx context.Context, ticket bool, host, key string) (grant, error)
}

type PostgresStore struct {
	DB       *sql.DB
	Timeouts config.Timing
}

func (s PostgresStore) put(ctx context.Context, ticket bool, host string, value grant, ttl time.Duration) (string, error) {
	key := rand.Text()
	hash := sha256.Sum256([]byte(key))
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO gateway_grant (key_hash, ticket, host, member_id, session_id, workspace_id, binding_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, statement_timestamp() + $8 * interval '1 second')`,
		hash[:], ticket, host, value.user.MemberID, value.user.SessionID, value.workspace, value.binding, ttl.Seconds())
	return key, err
}

func (s PostgresStore) get(ctx context.Context, ticket bool, host, key string) (grant, error) {
	const fields = "member_id, session_id, workspace_id, binding_hash, expires_at"
	const predicate = " WHERE key_hash = $1 AND host = $2 AND ticket = $3 AND expires_at > statement_timestamp()"
	query := "SELECT " + fields + " FROM gateway_grant" + predicate
	if ticket {
		query = "DELETE FROM gateway_grant" + predicate + " RETURNING " + fields
	}
	hash := sha256.Sum256([]byte(key))
	var value grant
	err := s.DB.QueryRowContext(ctx, query, hash[:], host, ticket).Scan(
		&value.user.MemberID, &value.user.SessionID, &value.workspace, &value.binding, &value.expires)
	return value, err
}

func (s PostgresStore) RunCleanup(ctx context.Context, report func(error)) {
	timer := time.NewTicker(s.Timeouts.Get(config.GrantCleanupInterval))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			cleanup, cancel := context.WithTimeout(ctx, s.Timeouts.Get(config.GrantCleanupTimeout))
			_, err := s.DB.ExecContext(cleanup, "DELETE FROM gateway_grant WHERE expires_at <= statement_timestamp()")
			cancel()
			if err != nil && ctx.Err() == nil {
				report(err)
			}
		}
	}
}
