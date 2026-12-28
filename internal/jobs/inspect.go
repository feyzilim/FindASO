package jobs

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Inspect exposes job identity and scope without provider payloads, job
// arguments, free-form errors or credentials. Actions recheck under lock.
func Inspect(ctx context.Context, p *pgxpool.Pool, kind, state string, id int64, limit, offset int) (json.RawMessage, error) {
	var raw json.RawMessage
	e := p.QueryRow(ctx, `WITH runs AS (
 SELECT 'search' AS kind,r.id,r.state,r.scheduled_at,r.retry_at,r.job_id,r.attempt_id,r.watch_id,NULL::text AS country,NULL::text AS locale,NULL::bigint[] AS ids,r.auto_lookup
 FROM search_runs r WHERE $1 IN ('','search') AND ($2::bigint=0 OR r.id=$2)
 UNION ALL SELECT 'lookup',r.id,r.state,r.scheduled_at,r.retry_at,r.job_id,r.attempt_id,NULL,r.country,r.locale,r.ids,false FROM lookup_runs r WHERE $1 IN ('','lookup') AND ($2::bigint=0 OR r.id=$2)
 UNION ALL SELECT 'ads',r.id,r.state,r.created_at,r.resume_at,NULL,r.attempt_id,NULL,r.query->>'country',NULL,NULL,false FROM ads_runs r WHERE $1 IN ('','ads') AND ($2::bigint=0 OR r.id=$2)
 ),page AS (
 SELECT * FROM runs WHERE $3='' OR state=$3 OR ($3='pending' AND state IN ('queued','processing','fetching')) OR ($3='failed' AND state='invalid')
 ORDER BY scheduled_at DESC,kind,id DESC LIMIT $4 OFFSET $5
 )
 SELECT coalesce(json_agg(v),'[]'::json) FROM (
 SELECT p.kind,p.id run_id,p.state,p.scheduled_at,p.retry_at,p.ids app_ids,p.auto_lookup,p.watch_id,w.term,coalesce(w.country,p.country) country,coalesce(w.locale,p.locale) locale,
 j.state river_state,j.scheduled_at next_at,
 CASE p.kind WHEN 'search' THEN (SELECT count(*) FROM http_attempts WHERE run_id=p.id)
 WHEN 'lookup' THEN (SELECT count(*) FROM http_attempts WHERE lookup_run_id=p.id)
 ELSE (SELECT count(*) FROM http_attempts WHERE ads_run_id=p.id) END attempts,
 coalesce(p.state IN ('queued','processing') AND j.state IN ('available','pending','retryable','scheduled') AND j.queue=CASE p.state WHEN 'queued' THEN 'fetch' ELSE 'parse' END
 AND j.kind=p.kind||'_'||j.queue AND j.args->>'run_id'=p.id::text,false) cancellable,
 p.kind<>'ads' AND p.state IN ('failed','invalid') retryable,
 h.status=200 AND p.state IN ('failed','invalid','done','processing') replayable,
 h.status http_status FROM page p LEFT JOIN search_watches w ON w.id=p.watch_id LEFT JOIN river_job j ON j.id=p.job_id
 LEFT JOIN http_responses h ON h.attempt_id=p.attempt_id ORDER BY p.scheduled_at DESC,p.kind,p.id DESC) v`, kind, id, state, limit, offset).Scan(&raw)
	return raw, e
}

func RunScope(ctx context.Context, db CommandDB, kind string, id int64, top bool) (json.RawMessage, error) {
	var q string
	switch kind {
	case "lookup":
		q = `SELECT json_build_object('state',state,'country',country,'locale',locale,'apps',ids,'count',cardinality(ids)) FROM lookup_runs WHERE id=$1`
	case "ads":
		q = `SELECT json_build_object('state',state,'country',query->>'country') FROM ads_runs WHERE id=$1`
	default:
		q = `SELECT json_build_object('state',r.state,'term',w.term,'country',w.country,'locale',w.locale,'auto_lookup',r.auto_lookup,'max_apps',(SELECT count(*) FROM search_results WHERE run_id=r.id AND position<=`
		if top {
			q += "10"
		} else {
			q += "200"
		}
		q += `)) FROM search_runs r JOIN search_watches w ON w.id=r.watch_id WHERE r.id=$1`
	}
	var out json.RawMessage
	e := db.QueryRow(ctx, q, id).Scan(&out)
	return out, e
}
