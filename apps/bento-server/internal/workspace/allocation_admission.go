package workspace

import (
	"context"
	"errors"

	"github.com/lib/pq"
)

// This deployment has one configured Provider. The database owns the admission
// decision for its new Workspace rows, including inserts from older replicas.
const allocationAdmissionSchema = `
CREATE TABLE IF NOT EXISTS workspace_allocation_admission (
 backend text PRIMARY KEY CHECK (backend = 'kubernetes'),
 enabled boolean NOT NULL
);
INSERT INTO workspace_allocation_admission (backend, enabled) VALUES ('kubernetes', true)
 ON CONFLICT (backend) DO NOTHING;
CREATE OR REPLACE FUNCTION require_workspace_allocation_admission() RETURNS trigger
 LANGUAGE plpgsql AS $$
DECLARE allocation_enabled boolean;
BEGIN
 SELECT enabled INTO allocation_enabled FROM workspace_allocation_admission
 WHERE backend = 'kubernetes' FOR SHARE;
 IF allocation_enabled IS DISTINCT FROM true THEN
   RAISE EXCEPTION USING ERRCODE = 'P1303', MESSAGE = 'Workspace allocation is paused';
 END IF;
 RETURN NULL;
END;
$$;
CREATE OR REPLACE TRIGGER require_workspace_allocation_admission
 AFTER INSERT ON default_workspace FOR EACH ROW EXECUTE FUNCTION require_workspace_allocation_admission();`

const allocationPausedCode = "workspace_allocation_paused"

func allocationPaused(err error) bool {
	var pg *pq.Error
	return errors.As(err, &pg) && pg.Code == "P1303"
}

func (s Service) allocationEnabled(ctx context.Context) (bool, error) {
	var enabled bool
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(
 (SELECT enabled FROM workspace_allocation_admission WHERE backend = 'kubernetes'), false)`).Scan(&enabled)
	return enabled, err
}

// AllocationEnabled reports the current shared maintenance state.
func (s Service) AllocationEnabled(ctx context.Context) (bool, error) {
	return s.allocationEnabled(ctx)
}
