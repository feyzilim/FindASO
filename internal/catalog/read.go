package catalog

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Run reports all physical attempts and a per-ID outcome. NULL means there
// was no validated observation, which is distinct from a missing application.
func Run(ctx context.Context, pool *pgxpool.Pool, id int64) (json.RawMessage, error) {
	var body json.RawMessage
	err := pool.QueryRow(ctx, `SELECT json_build_object(
        'lookup_run_id',r.id,'state',r.state,'country',r.country,'locale',r.locale,
        'requested_locale',r.requested_locale,'language',r.language,'content_language',h.content_language,
        'scheduled_at',r.scheduled_at,'received_at',h.received_at,'attempt_id',r.attempt_id,
        'fresh_until',h.fresh_until,'reuse_until',r.reuse_until,'retry_at',r.retry_at,
        'result_count',r.result_count,'error_message',r.error_message,
        'cancelled_at',r.cancelled_at,'retry_of',r.retry_of,
        'retried_by',(SELECT id FROM lookup_runs WHERE retry_of=r.id),
        'apps',(SELECT json_agg(json_build_object('track_id',x.id,'returned',
            CASE WHEN o.attempt_id IS NOT NULL THEN o.version_id IS NOT NULL END) ORDER BY x.id)
            FROM unnest(r.ids) x(id) LEFT JOIN app_observations o ON o.attempt_id=r.attempt_id AND o.track_id=x.id),
        'attempts',coalesce((SELECT json_agg(json_build_object('attempt_id',a.id,'started_at',a.started_at,
            'status',b.status,'received_at',b.received_at,'retry_after',b.retry_after,'error_message',b.error_message) ORDER BY a.id)
            FROM http_attempts a LEFT JOIN http_responses b ON b.attempt_id=a.id WHERE a.lookup_run_id=r.id),'[]'::json))
        FROM lookup_runs r LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id WHERE r.id=$1`, id).Scan(&body)
	return body, err
}

func Status(ctx context.Context, pool *pgxpool.Pool) (json.RawMessage, error) {
	var body json.RawMessage
	err := pool.QueryRow(ctx, `SELECT json_build_object(
        'active_targets',(SELECT count(*) FROM lookup_targets WHERE active),
        'queued',count(*) FILTER(WHERE state='queued'),
        'processing',count(*) FILTER(WHERE state='processing'),
        'oldest_pending_at',min(scheduled_at),
        'last_success_at',(SELECT h.received_at FROM http_responses h JOIN lookup_runs r ON r.attempt_id=h.attempt_id
            WHERE r.state='done' ORDER BY h.received_at DESC LIMIT 1),
        'failed_24h',(SELECT count(*) FROM lookup_runs WHERE state IN ('failed','invalid') AND scheduled_at>=now()-interval '24 hours'))
        FROM lookup_runs WHERE state IN ('queued','processing')`).Scan(&body)
	return body, err
}

// ScopedLookup never exposes the other members of a shared batch. Bind
// metadata to this receipt, even after a newer Lookup has completed.
func ScopedLookup(ctx context.Context, p *pgxpool.Pool, id, app int64, detail bool) (json.RawMessage, error) {
	var raw json.RawMessage
	err := p.QueryRow(ctx, `SELECT json_build_object('run_id',r.id,'app_id',x.id,'state',r.state,'country',r.country,'locale',r.locale,
 'observed_at',h.received_at,'retry_at',r.retry_at,'reuse_until',r.reuse_until,
 'active',t.active,'next_at',t.next_at,
 'outcome',CASE WHEN o.attempt_id IS NULL THEN 'unmeasured' WHEN o.version_id IS NULL THEN 'not_returned' ELSE 'returned' END,
 'metadata',CASE WHEN $3 THEN v.metadata END)
 FROM lookup_runs r CROSS JOIN LATERAL unnest(r.ids) x(id)
 LEFT JOIN lookup_targets t ON t.track_id=x.id AND t.country=r.country AND t.locale=r.locale
 LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id
 LEFT JOIN app_observations o ON o.attempt_id=r.attempt_id AND o.track_id=x.id
 LEFT JOIN app_versions v ON v.id=o.version_id WHERE r.id=$1 AND x.id=$2`, id, app, detail).Scan(&raw)
	return raw, err
}
