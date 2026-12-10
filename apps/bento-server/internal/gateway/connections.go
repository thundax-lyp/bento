package gateway

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

const connectionCheckInterval = 10 * time.Second

// RunConnectionChecks supplies the cross-replica path when a local cancellation
// cannot reach a stream. It uses login session IDs, which exit deletes even
// when the member is restored before the next check.
func (g *Gateway) RunConnectionChecks(ctx context.Context, db *sql.DB, report func(error)) {
	ticker := time.NewTicker(connectionCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := g.checkConnections(ctx, db); err != nil && ctx.Err() == nil {
				report(err)
			}
		}
	}
}

func (g *Gateway) checkConnections(ctx context.Context, db *sql.DB) error {
	// Only act on the snapshot we check. Requests registered later already
	// check persisted authorization themselves before contacting the backend.
	var connections []*connection
	ids := make(map[string]struct{})
	g.connections.Range(func(key, _ any) bool {
		conn := key.(*connection)
		connections = append(connections, conn)
		ids[conn.user.SessionID] = struct{}{}
		return true
	})
	if len(connections) == 0 {
		return nil
	}
	query, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	active, err := auth.ActiveSessions(query, db, slices.Collect(maps.Keys(ids)))
	for _, conn := range connections {
		// An unavailable database cannot extend the lifetime of an
		// authorization that the Gateway can no longer verify.
		if err != nil || active[conn.user.SessionID] != conn.user.MemberID {
			conn.cancel()
		}
	}
	return err
}
