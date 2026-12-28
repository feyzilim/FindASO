package ads

import (
	"context"
	"encoding/json"
)

const fields = `r.id AS ads_run_id, CASE WHEN r.query ? 'terms' THEN 'keywords' ELSE 'report' END AS kind,
	r.created_at, r.query,
	CASE WHEN r.state='fetching' AND r.resume_at<=now() THEN 'interrupted' ELSE r.state END AS state,
	a.id AS attempt_id, h.status AS http_status, h.received_at, r.row_count, r.total_count,
	r.rate_limit, r.remaining, r.reset_seconds, h.retry_after, r.resume_at, r.error_message`

const joins = `FROM ads_runs r JOIN http_attempts a ON a.ads_run_id=r.id
	LEFT JOIN http_responses h ON h.attempt_id=a.id`

func (s *Service) List(ctx context.Context) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.pool.QueryRow(ctx, `SELECT coalesce(json_agg(t ORDER BY t.ads_run_id DESC),'[]'::json)
		FROM (SELECT `+fields+` `+joins+` ORDER BY r.id DESC LIMIT 20) t`).Scan(&result)
	return result, err
}

// Report shows the original quota snapshot, never an estimate of live quota.
func (s *Service) Report(ctx context.Context, t Ticket) (json.RawMessage, string, error) {
	var result json.RawMessage
	var state string
	err := s.pool.QueryRow(ctx, `SELECT row_to_json(t),t.state FROM (
		SELECT `+fields+`, $2::boolean AS reused,
		CASE WHEN r.state='done' AND r.query ? 'terms' THEN coalesce((
			SELECT json_agg(json_build_object('country',k.country,'term',k.term,'score',k.score,
				'observed_at',k.observed_at) ORDER BY k.row_number)
			FROM ads_keyword_popularity k WHERE k.run_id=r.id),'[]'::json)
		WHEN r.state='done' THEN coalesce((
			SELECT json_agg(json_build_object(
				'country',p.country,'month',p.month,'genre',p.genre,'term',p.term,
				'rank_in_genre',p.rank_in_genre,'genre_score',p.genre_score,
				'score',p.score,'tier',p.tier) ORDER BY p.row_number)
			FROM ads_popularity p WHERE p.run_id=r.id),'[]'::json) END AS rows
		`+joins+` WHERE r.id=$1) t`, t.RunID, t.Reused).Scan(&result, &state)
	return result, state, err
}

// Finish also works when the CLI receives a response before River has picked
// up its job. Only one of them can write the rows.
func (s *Service) Finish(ctx context.Context, id int64) error {
	return s.process(ctx, id, false)
}
