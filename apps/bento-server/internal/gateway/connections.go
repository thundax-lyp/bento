package gateway

import (
	"cmp"
	"context"
	"database/sql"
	"maps"
	"slices"
	"time"

	"github.com/lib/pq"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

// RunConnectionChecks supplies the cross-replica path when a local cancellation
// cannot reach a stream. It checks persisted routes and login session IDs, which exit deletes even
// when the member is restored before the next check.
func (g *Gateway) RunConnectionChecks(ctx context.Context, db *sql.DB, report func(error)) {
	ticker := time.NewTicker(cmp.Or(g.Timing.ConnectionCheckInterval, config.DefaultConnectionCheckInterval))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := g.checkConnections(ctx, db); err != nil && ctx.Err() == nil {
				report(err)
			}
			if g.Quota != nil {
				g.Quota.retryReleases(ctx)
			}
		}
	}
}

func (g *Gateway) checkConnections(ctx context.Context, db *sql.DB) error {
	// Only act on the snapshot we check. Requests registered later already
	// check persisted authorization themselves before contacting the backend.
	connections := make(map[*connection]streamRoute)
	ids := make(map[string]struct{})
	workspaces := make(map[string]struct{})
	g.connections.Range(func(key, value any) bool {
		conn := key.(*connection)
		connections[conn] = value.(streamRoute)
		ids[conn.user.SessionID] = struct{}{}
		workspaces[conn.workspace] = struct{}{}
		return true
	})
	if len(connections) == 0 {
		return nil
	}
	query, cancel := context.WithTimeout(ctx, g.Timeouts.Get(config.GatewayAuthQuery))
	defer cancel()
	active, err := auth.ActiveSessions(query, db, slices.Collect(maps.Keys(ids)))
	var routes map[string]streamRoute
	if err == nil {
		routes, err = currentRoutes(query, db, slices.Collect(maps.Keys(workspaces)))
	}
	for conn, route := range connections {
		current, ok := routes[conn.workspace]
		// An unavailable database cannot extend the lifetime of an
		// authorization that the Gateway can no longer verify.
		if err != nil || active[conn.user.SessionID] != conn.user.MemberID || !ok || (route.target != "" && route != current) {
			conn.cancel()
		}
	}
	return err
}

// An empty route is registered while the request is still authorizing.
type streamRoute struct{ instance, version, target string }

func currentRoutes(ctx context.Context, db *sql.DB, ids []string) (map[string]streamRoute, error) {
	rows, err := db.QueryContext(ctx, `SELECT workspace_id,instance,version,target FROM default_workspace
 WHERE workspace_id = ANY($1) AND binding_mismatch_at IS NULL
 AND instance IS NOT NULL AND version IS NOT NULL AND target IS NOT NULL`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	routes := make(map[string]streamRoute, len(ids))
	for rows.Next() {
		var id string
		var route streamRoute
		if err := rows.Scan(&id, &route.instance, &route.version, &route.target); err != nil {
			return nil, err
		}
		routes[id] = route
	}
	return routes, rows.Err()
}
