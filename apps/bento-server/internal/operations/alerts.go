package operations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

const Schema = `
CREATE TABLE IF NOT EXISTS bento_dependency_observation (
 kind text NOT NULL CHECK (kind IN ('proxy_unavailable','storage_unavailable')),
 workspace_id text NOT NULL,
 operation_id text NOT NULL,
 binding_version text NOT NULL,
 observed_at timestamptz NOT NULL,
 failing boolean NOT NULL,
 PRIMARY KEY (kind, workspace_id)
);
CREATE TABLE IF NOT EXISTS bento_operations_alert (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 kind text NOT NULL,
 scope text NOT NULL,
 workspace_id text NOT NULL,
 operation_id text NOT NULL,
 opened_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 resolved_at timestamptz,
 result text
);
CREATE UNIQUE INDEX IF NOT EXISTS bento_operations_alert_active
 ON bento_operations_alert(kind, scope) WHERE resolved_at IS NULL;
CREATE TABLE IF NOT EXISTS bento_operations_delivery (
 event_id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 payload jsonb NOT NULL
);
`

type Monitor struct {
	DB                  *sql.DB
	Webhook             string
	ConnectionLimit     int
	AllocationThreshold int
	CapacityPercent     int
}

type alert struct {
	ID          int64      `json:"id"`
	Kind        string     `json:"kind"`
	Scope       string     `json:"scope"`
	WorkspaceID string     `json:"workspaceId,omitempty"`
	OperationID string     `json:"operationId,omitempty"`
	OpenedAt    time.Time  `json:"openedAt"`
	ResolvedAt  *time.Time `json:"resolvedAt,omitempty"`
	Result      *string    `json:"result,omitempty"`
}

func (m Monitor) Observe(ctx context.Context, kind, workspace, version string, failing bool, at time.Time) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, `
 INSERT INTO bento_dependency_observation(kind, workspace_id, operation_id, binding_version, observed_at, failing)
 SELECT $1, workspace_id, operation_id, $5, $4, $3 FROM default_workspace
 WHERE workspace_id = $2 AND NOT archived AND NOT released AND NOT closing AND COALESCE(version, '') = $5
 ON CONFLICT (kind, workspace_id) DO UPDATE SET operation_id = excluded.operation_id,
 binding_version = excluded.binding_version, observed_at = excluded.observed_at, failing = excluded.failing
 WHERE bento_dependency_observation.observed_at < excluded.observed_at`, kind, workspace, failing, at, version)
	if err != nil {
		log.Print("could not persist Bento dependency observation")
	}
}

const reconcile = `
WITH failed AS MATERIALIZED (
 SELECT workspace_id, operation_id FROM default_workspace
 WHERE initial_create_rejected AND instance IS NULL AND NOT archived AND NOT closing AND NOT released
 ), active AS MATERIALIZED (
 SELECT 'allocation_errors'::text AS kind, workspace_id AS scope, workspace_id, operation_id FROM failed
 WHERE (SELECT count(*) FROM failed) >= $1
 UNION ALL
 SELECT 'connection_capacity', w.workspace_id, w.workspace_id, w.operation_id
 FROM default_workspace w JOIN (
   SELECT member_id FROM gateway_connection_slot WHERE kind = 'connection' GROUP BY member_id HAVING count(*)::numeric * 100 >= $2::numeric * $3::int
 ) slots USING (member_id) WHERE $2 > 0 AND NOT w.archived
 UNION ALL
 SELECT d.kind, d.workspace_id, d.workspace_id, d.operation_id
 FROM bento_dependency_observation d JOIN default_workspace w USING (workspace_id, operation_id)
 WHERE d.failing AND d.binding_version = COALESCE(w.version, '') AND NOT w.archived AND NOT w.released AND NOT w.closing
 UNION ALL
 SELECT 'confirmation_overdue', operation_id, workspace_id, operation_id
 FROM workspace_confirmation_case WHERE closed_at IS NULL
 ), resolved AS (
 UPDATE bento_operations_alert a SET resolved_at = statement_timestamp(), result = CASE
 WHEN a.kind = 'connection_capacity' AND EXISTS (SELECT 1 FROM default_workspace w
 WHERE w.workspace_id = a.workspace_id AND NOT w.archived) THEN 'below_capacity_threshold'
 WHEN a.kind = 'allocation_errors' AND EXISTS (SELECT 1 FROM default_workspace w
 WHERE w.workspace_id = a.workspace_id AND w.instance IS NOT NULL) THEN 'allocation_ready'
 WHEN a.kind = 'allocation_errors' AND EXISTS (SELECT 1 FROM failed f WHERE f.workspace_id = a.workspace_id)
 THEN 'below_error_threshold'
 WHEN a.kind = 'allocation_errors' AND EXISTS (SELECT 1 FROM default_workspace w
 WHERE w.workspace_id = a.workspace_id AND NOT w.archived AND NOT w.closing AND NOT w.released)
 THEN 'rejection_cleared'
 WHEN a.kind = 'confirmation_overdue' THEN 'confirmation_case_closed'
 WHEN EXISTS (SELECT 1 FROM bento_dependency_observation d WHERE d.kind = a.kind AND d.workspace_id = a.workspace_id
 AND d.operation_id = a.operation_id AND NOT d.failing) THEN 'healthy_observed'
 ELSE 'scope_retired' END
 WHERE a.resolved_at IS NULL AND NOT EXISTS
 (SELECT 1 FROM active c WHERE (c.kind, c.scope) = (a.kind, a.scope))
 RETURNING a.*
 ), opened AS (
 INSERT INTO bento_operations_alert (kind, scope, workspace_id, operation_id)
 SELECT c.kind, c.scope, c.workspace_id, c.operation_id FROM active c
 WHERE NOT EXISTS (SELECT 1 FROM bento_operations_alert a WHERE a.resolved_at IS NULL AND (a.kind, a.scope) = (c.kind, c.scope))
 ON CONFLICT (kind, scope) WHERE resolved_at IS NULL DO NOTHING RETURNING *
 )
 SELECT * FROM opened UNION ALL SELECT * FROM resolved`

func readAlerts(rows *sql.Rows) ([]alert, error) {
	defer rows.Close()
	alerts := []alert{}
	for rows.Next() {
		var a alert
		if err := rows.Scan(&a.ID, &a.Kind, &a.Scope, &a.WorkspaceID, &a.OperationID, &a.OpenedAt, &a.ResolvedAt, &a.Result); err != nil {
			return nil, err
		}
		alerts = append(alerts, a)
	}
	return alerts, rows.Err()
}

func (m Monitor) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, interval)
		err := m.collect(attempt)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Print("could not reconcile Bento operations alerts")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m Monitor) collect(ctx context.Context) error {
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Acquire the lock in a separate statement so this replica reads a fresh
	// snapshot after any competing collector commits.
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(967876411)"); err != nil {
		return err
	}
	// Legacy capacity alerts lack the original operation. Repair only live
	// alerts with a matching immutable workspace, before they can resolve.
	// Never rewrite queued payloads under an existing delivery key.
	if _, err := tx.ExecContext(ctx, `UPDATE bento_operations_alert a
 SET operation_id = w.operation_id FROM default_workspace w
 WHERE a.kind='connection_capacity' AND a.operation_id='' AND a.resolved_at IS NULL
 AND a.workspace_id=w.workspace_id AND a.scope=w.workspace_id`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, reconcile, m.AllocationThreshold, m.ConnectionLimit, m.CapacityPercent)
	if err != nil {
		return err
	}
	alerts, err := readAlerts(rows)
	if err != nil {
		return err
	}
	for _, a := range alerts {
		payload, _ := json.Marshal(a)
		if _, err := tx.ExecContext(ctx, "INSERT INTO bento_operations_delivery(payload) SELECT $1::jsonb WHERE $2", string(payload), m.Webhook != ""); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, a := range alerts {
		payload, _ := json.Marshal(a)
		log.Printf("bento_operations_alert %s", payload)
	}
	return nil
}

func (m Monitor) Register(mux *http.ServeMux, session func(*http.Request) (auth.Session, error)) {
	mux.HandleFunc("GET /api/v1/maintenance/alerts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		s, err := session(r)
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		role, err := auth.ReadRole(ctx, m.DB, s.MemberID)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if role != auth.Maintainer {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		rows, err := m.DB.QueryContext(ctx, `SELECT * FROM bento_operations_alert
 WHERE ($1 = '' OR id::text = $1) ORDER BY resolved_at IS NOT NULL, id DESC LIMIT 100`, r.URL.Query().Get("id"))
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		alerts, err := readAlerts(rows)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("id") == "" {
			_ = json.NewEncoder(w).Encode(alerts)
			return
		}
		if len(alerts) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		a := alerts[0]
		detail := struct {
			alert
			Operation *operation `json:"operation,omitempty"`
		}{alert: a}
		if a.OperationID != "" {
			op, err := m.readOperation(ctx, a.OperationID)
			if err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			detail.Operation = op
		}
		_ = json.NewEncoder(w).Encode(detail)
	})
}

type operation struct {
	Kind       string    `json:"kind"`
	StartedAt  time.Time `json:"startedAt"`
	Pending    bool      `json:"pending"`
	Evidence   *string   `json:"evidence,omitempty"`
	Residual   *string   `json:"residual,omitempty"`
	NextAction *string   `json:"nextAction,omitempty"`
}

func (m Monitor) readOperation(ctx context.Context, operationID string) (*operation, error) {
	var op operation
	err := m.DB.QueryRowContext(ctx, `SELECT kind, started_at, pending,
 CASE WHEN NOT pending THEN evidence END, CASE WHEN NOT pending THEN residual END,
 CASE WHEN NOT pending THEN next_action END
 FROM workspace_confirmation_source WHERE operation_id = $1`, operationID).
		Scan(&op.Kind, &op.StartedAt, &op.Pending, &op.Evidence, &op.Residual, &op.NextAction)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &op, err
}
