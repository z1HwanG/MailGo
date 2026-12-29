package store

import "context"

// OutboundQueueMetrics holds aggregate queue gauges computed by PostgreSQL.
type OutboundQueueMetrics struct {
	Pending           int
	OldestWaitSeconds float64
	Failed            int
}

// OutboundQueueMetrics returns unfinished count, oldest unfinished age in seconds,
// and terminal failed count in a single aggregate query.
func (d *DB) OutboundQueueMetrics(ctx context.Context) (OutboundQueueMetrics, error) {
	var out OutboundQueueMetrics
	err := d.Pool.QueryRow(ctx, `SELECT
		(COUNT(*) FILTER (WHERE NOT done))::int,
		COALESCE(GREATEST(0, EXTRACT(EPOCH FROM (now() - MIN(created_at) FILTER (WHERE NOT done)))), 0)::float8,
		(COUNT(*) FILTER (WHERE done AND outcome = 'failed'))::int
		FROM outbound_queue`).Scan(&out.Pending, &out.OldestWaitSeconds, &out.Failed)
	return out, err
}
