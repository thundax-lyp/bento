package workspace

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

// Older opens have no persisted acceptance time. Capture the first possible
// observation once at migration, independently of the retry schedule. A binding
// mismatch can keep an existing initial case open, but a previously bound
// Workspace starts a separate case dated to the first mismatch. Retain the
// closed case as a source for alert detail even after a later recurrence.
const confirmationCaseSchema = `
ALTER TABLE default_workspace ADD COLUMN IF NOT EXISTS open_accepted_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE workspace_reopen_operation ADD COLUMN IF NOT EXISTS accepted_at timestamptz NOT NULL DEFAULT now();
CREATE TABLE IF NOT EXISTS workspace_confirmation_case (
 operation_id text PRIMARY KEY,
 workspace_id text NOT NULL REFERENCES default_workspace(workspace_id),
 kind text NOT NULL,
 started_at timestamptz NOT NULL,
 reminded_at timestamptz NOT NULL,
 closed_at timestamptz,
 evidence text,
 residual text,
 next_action text
);
ALTER TABLE workspace_confirmation_case ADD COLUMN IF NOT EXISTS closed_by text;
CREATE INDEX IF NOT EXISTS workspace_confirmation_case_open ON workspace_confirmation_case(reminded_at, operation_id)
 WHERE closed_at IS NULL;
CREATE INDEX IF NOT EXISTS workspace_confirmation_case_workspace ON workspace_confirmation_case(workspace_id);
CREATE OR REPLACE VIEW workspace_confirmation_source AS
 SELECT w.operation_id, w.workspace_id, 'initial_open'::text AS kind,
 w.open_accepted_at AS started_at, (w.instance IS NULL OR w.binding_mismatch_at IS NOT NULL) AS pending,
 'initial_binding_recorded'::text AS evidence, 'workspace_volume'::text AS residual,
 'check_workspace_access'::text AS next_action, w.instance IS NULL AS may_start_reminder
 FROM default_workspace w
 UNION ALL
 SELECT 'binding:' || w.operation_id || ':' || extract(epoch FROM m.since)::text,
 w.workspace_id, 'binding_check', m.since, true, NULL, 'workspace_volume', 'check_workspace_access', true
 FROM default_workspace w
 CROSS JOIN LATERAL (SELECT COALESCE(w.mismatch_since,w.binding_mismatch_at) AS since) m
 WHERE w.instance IS NOT NULL AND w.binding_mismatch_at IS NOT NULL
 AND NOT EXISTS (SELECT 1 FROM workspace_confirmation_case c
 WHERE c.operation_id=w.operation_id AND c.closed_at IS NULL)
 UNION ALL
 SELECT c.operation_id, c.workspace_id, c.kind, c.started_at, false,
 'binding_rechecked', 'workspace_volume', 'check_workspace_access', false
 FROM workspace_confirmation_case c JOIN default_workspace w USING (workspace_id)
 WHERE c.kind='binding_check' AND (c.closed_at IS NOT NULL OR w.binding_mismatch_at IS NULL
 OR c.started_at IS DISTINCT FROM COALESCE(w.mismatch_since,w.binding_mismatch_at))
 UNION ALL
 SELECT r.operation_id, r.workspace_id, 'reopen', r.accepted_at, r.status <> 'succeeded',
 'replacement_binding_recorded', 'workspace_volume', 'check_workspace_access', true
 FROM workspace_reopen_operation r
 UNION ALL
 SELECT c.operation_id, c.workspace_id, c.kind, c.created_at, c.status <> 'succeeded',
 'write_release_confirmed', 'retained_workspace_volume', 'check_reopen_eligibility', true
 FROM workspace_close_operation c
 WHERE NOT EXISTS (
  SELECT 1 FROM workspace_member_exit e
  WHERE e.close_operation_id = c.operation_id AND c.idempotency_key = 'exit:' || e.operation_id
 )
 UNION ALL
 SELECT e.operation_id, e.workspace_id, 'exit', e.effective_at,
 e.resumed_at IS NULL AND NOT COALESCE(
 w.released AND NOT w.closing AND w.binding_mismatch_at IS NULL AND c.status = 'succeeded'
 AND (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume) =
     (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume), false),
 CASE WHEN e.resumed_at IS NULL THEN 'write_release_confirmed' ELSE 'retained_workspace_reopen_reserved' END,
 'workspace_volume', 'check_disposition', true
 FROM workspace_member_exit e JOIN default_workspace w USING (workspace_id)
 LEFT JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id AND c.workspace_id = w.workspace_id
 UNION ALL
 SELECT d.operation_id, d.workspace_id, 'destroy', d.accepted_at, d.online_deleted_at IS NULL OR d.storage_receipt IS NULL,
 'online_deletion_and_storage_confirmed', 'capacity_backups',
 'check_destruction_receipts', true
 FROM workspace_destruction_operation d;`

func (s Service) RunConfirmationCases(ctx context.Context) {
	s.runOperationWorker(ctx, func(ctx context.Context) error {
		return s.reconcileConfirmationCases(ctx, time.Time{})
	})
}

func (s Service) reconcileConfirmationCases(ctx context.Context, observation time.Time) error {
	var at any
	if !observation.IsZero() {
		at = observation
	}
	// The case row is the durable reminder and audit. The two writes target
	// disjoint source states in a single snapshot. A competing replica cannot
	// duplicate the reminder or overwrite a recorded conclusion.
	_, err := s.DB.ExecContext(ctx, `WITH observation AS (
 SELECT COALESCE($1::timestamptz, statement_timestamp()) AS at
), added AS (
 INSERT INTO workspace_confirmation_case (operation_id, workspace_id, kind, started_at, reminded_at)
 SELECT operation_id, workspace_id, kind, started_at, at
 FROM workspace_confirmation_source CROSS JOIN observation
 WHERE pending AND may_start_reminder AND started_at <= at - $2 * interval '1 millisecond'
 ON CONFLICT (operation_id) DO NOTHING
)
UPDATE workspace_confirmation_case c
 SET closed_at = at, closed_by = 'system:confirmation-reconciler', evidence = src.evidence, residual = src.residual, next_action = src.next_action
 FROM workspace_confirmation_source src CROSS JOIN observation
 WHERE src.operation_id = c.operation_id AND NOT src.pending AND c.closed_at IS NULL AND c.reminded_at <= at`,
		at, s.Timeouts.Get(config.ConfirmationAge).Milliseconds())
	return err
}

type confirmationCase struct {
	OperationID string     `json:"operationId"`
	WorkspaceID string     `json:"workspaceId"`
	Kind        string     `json:"kind"`
	StartedAt   time.Time  `json:"startedAt"`
	RemindedAt  time.Time  `json:"remindedAt"`
	ClosedAt    *time.Time `json:"closedAt,omitempty"`
	Status      string     `json:"status"`
	ClosedBy    *string    `json:"closedBy,omitempty"`
	Evidence    *string    `json:"evidence,omitempty"`
	Residual    *string    `json:"residual,omitempty"`
	NextAction  *string    `json:"nextAction,omitempty"`
}

func (s Service) confirmationCasesHandler(operator bool, readSession func(*http.Request) (auth.Session, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		session, status := workspaceSession(r, readSession)
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if operator && !s.isOperator(r.Context(), session.MemberID) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		cases, err := s.readConfirmationCases(r.Context(), session.MemberID, operator, r.URL.Query().Get("workspaceId"))
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cases)
	}
}

func (s Service) readConfirmationCases(ctx context.Context, member string, operator bool, workspaceID string) ([]confirmationCase, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.operation_id, c.workspace_id, c.kind, c.started_at, c.reminded_at, c.closed_at,
 CASE WHEN c.closed_at IS NULL THEN 'protected' ELSE 'closed' END,
 CASE WHEN $2 THEN c.closed_by END, CASE WHEN $2 THEN c.evidence END, CASE WHEN $2 THEN c.residual END, CASE WHEN $2 THEN c.next_action END
 FROM workspace_confirmation_case c JOIN default_workspace w USING (workspace_id)
 WHERE ($2 OR w.member_id = $1)
 AND ($3 = '' OR c.workspace_id = $3)
 ORDER BY c.closed_at IS NOT NULL, c.reminded_at DESC, c.operation_id`, member, operator, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []confirmationCase{}
	for rows.Next() {
		var c confirmationCase
		if err := rows.Scan(&c.OperationID, &c.WorkspaceID, &c.Kind, &c.StartedAt, &c.RemindedAt, &c.ClosedAt,
			&c.Status, &c.ClosedBy, &c.Evidence, &c.Residual, &c.NextAction); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
