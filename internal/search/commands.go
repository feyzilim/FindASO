package search

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"findaso/internal/apple"
	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
)

func (s *Service) ArchivedIn(ctx context.Context, tx pgx.Tx, id int64, lookup bool) ([]catalog.Ticket, error) {
	mode := replaySearch
	if lookup {
		mode = lookupSearch
	}
	return s.processTx(ctx, tx, id, mode)
}

func LoopSettings(ctx context.Context, db jobs.CommandDB) (LoopSetting, error) {
	var v LoopSetting
	err := db.QueryRow(ctx, `SELECT enabled,coalesce(target_country,''),coalesce(target_locale,''),updated_at FROM loop_settings FOR UPDATE`).Scan(&v.Enabled, &v.Target.Country, &v.Target.Locale, &v.UpdatedAt)
	v.Target.Mode = "all"
	if v.Target.Country != "" {
		v.Target.Mode = "market"
	}
	return v, err
}

type WatchSetting struct {
	ID      int64      `json:"id"`
	Term    string     `json:"term"`
	Country string     `json:"country"`
	Locale  string     `json:"locale"`
	Seconds int        `json:"interval_seconds"`
	Active  bool       `json:"active"`
	Lookup  bool       `json:"lookup"`
	Hidden  bool       `json:"hidden"`
	Next    *time.Time `json:"next_at,omitempty"`
}

func WatchSettings(ctx context.Context, db jobs.CommandDB, id int64) (WatchSetting, error) {
	var w WatchSetting
	err := db.QueryRow(ctx, `SELECT id,term,country,locale,interval_seconds,active,auto_lookup,hidden_from_searches,next_at FROM search_watches WHERE id=$1 AND alias_of IS NULL FOR UPDATE`, id).Scan(&w.ID, &w.Term, &w.Country, &w.Locale, &w.Seconds, &w.Active, &w.Lookup, &w.Hidden, &w.Next)
	return w, err
}

// Editing a paused calendar never resumes it or launches a new measurement.
func UpdateWatch(ctx context.Context, tx pgx.Tx, id int64, hours int, lookup *bool) error {
	w, e := WatchSettings(ctx, tx, id)
	if e != nil {
		return e
	}
	if w.Seconds == 0 || hours != 0 && (hours < 24 || hours > 8760) {
		return ErrWatchQuery
	}
	if lookup != nil {
		w.Lookup = *lookup
	}
	if hours > 0 {
		w.Seconds = hours * 3600
	}
	_, e = tx.Exec(ctx, `UPDATE search_watches SET auto_lookup=$2,interval_seconds=$3,
 next_at=CASE WHEN active AND interval_seconds<>$3 THEN greatest(now()+make_interval(secs=>$3::int),
 (SELECT max(reuse_until) FROM search_runs WHERE watch_id=$1)) ELSE next_at END WHERE id=$1`, id, w.Lookup, w.Seconds)
	return e
}

type CandidateCheck struct {
	Available []string `json:"available"`
	Known     []string `json:"known"`
	Duplicate []string `json:"duplicate"`
	Invalid   []string `json:"invalid"`
}

func (d Discovery) Candidates(ctx context.Context, tx pgx.Tx, terms []string, lock bool) (CandidateCheck, error) {
	r := CandidateCheck{[]string{}, []string{}, []string{}, []string{}}
	if lock {
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('ai:' || $1::bigint::text,0))", d.TrackID); e != nil {
			return r, e
		}
	}
	cond := ""
	if lock {
		cond = " FOR SHARE"
	}
	if e := tx.QueryRow(ctx, "SELECT FROM tracked_apps WHERE track_id=$1 AND active"+cond, d.TrackID).Scan(); e != nil {
		return r, e
	}
	known, _, e := d.knownForAI(ctx, tx, nil)
	if e != nil {
		return r, e
	}
	if terms == nil {
		for _, v := range known {
			r.Known = append(r.Known, v)
		}
		slices.Sort(r.Known)
		return r, nil
	}
	seen := map[string]bool{}
	for _, v := range terms {
		cleaned := aiTerms(d.Locale, []string{v}, map[string]string{})
		if len(cleaned) == 0 {
			r.Invalid = append(r.Invalid, v)
			continue
		}
		term := cleaned[0]
		key := d.candidateKey(term)
		switch {
		case seen[key]:
			r.Duplicate = append(r.Duplicate, term)
		case known[key] != "":
			r.Known = append(r.Known, term)
		default:
			r.Available = append(r.Available, term)
		}
		seen[key] = true
	}
	return r, nil
}
func LinkAgent(ctx context.Context, tx pgx.Tx, app int64, t Ticket) error {
	if e := markWatchSource(ctx, tx, t.WatchID, "app"); e != nil {
		return e
	}
	_, e := tx.Exec(ctx, `INSERT INTO app_discovery_searches(track_id,run_id,reason) VALUES($1,$2,'agent')`, app, t.RunID)
	return e
}
func (d Discovery) PlanScope(ctx context.Context, db jobs.CommandDB) (json.RawMessage, error) {
	var raw json.RawMessage
	e := db.QueryRow(ctx, `SELECT json_build_object('mode',mode,'limit',coalesce(keyword_limit,batch_size),'ai',use_ai,'next_at',next_at,'operation',mcp_operation)
 FROM app_discovery_plans WHERE track_id=$1 AND country=$2 AND locale=$3 FOR UPDATE`, d.TrackID, d.Country, d.Locale).Scan(&raw)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil
	}
	return raw, e
}

func ModelScope(ctx context.Context, db jobs.CommandDB) (json.RawMessage, error) {
	var raw json.RawMessage
	e := db.QueryRow(ctx, `SELECT json_build_object('model',model,'settings_at',updated_at) FROM openrouter_settings WHERE id=1 FOR SHARE`).Scan(&raw)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, ErrAISettings
	}
	return raw, e
}
func (d Discovery) attachPlan(ctx context.Context, tx pgx.Tx, id string, ai bool) error {
	_, e := tx.Exec(ctx, `UPDATE app_discovery_plans SET mcp_operation=$4,
 approved_model=CASE WHEN $5 THEN (SELECT model FROM openrouter_settings WHERE id=1) END,
 approved_settings_at=CASE WHEN $5 THEN (SELECT updated_at FROM openrouter_settings WHERE id=1) END
 WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale, id, ai)
	return e
}
func Popularity(ctx context.Context, db jobs.CommandDB, country string, terms []string) (json.RawMessage, error) {
	keys := make([]string, len(terms))
	for i, t := range terms {
		keys[i] = apple.KeywordKey(t)
	}
	var out json.RawMessage
	e := db.QueryRow(ctx, `SELECT coalesce(json_agg(v ORDER BY v.ord),'[]') FROM (SELECT w.term,w.country,w.ord,`+popularityFields+`
 FROM (SELECT $1::text AS country,q.* FROM unnest($2::text[],$3::text[]) WITH ORDINALITY q(term,keyword_key,ord)) w `+popularityJoin+`) v`, country, terms, keys).Scan(&out)
	return out, e
}

func (d Discovery) AIHistory(ctx context.Context, db jobs.CommandDB, id int64) (json.RawMessage, error) {
	var v json.RawMessage
	e := db.QueryRow(ctx, `SELECT json_build_object('run_id',id,'app_id',track_id,'country',country,'locale',locale,'model',model,
 'state',state,'terms',terms,'created_at',created_at,'observed_at',received_at)
 FROM discovery_ai_runs WHERE track_id=$1 AND country=$2 AND locale=$3 AND ($4::bigint=0 OR id=$4)
 ORDER BY id DESC LIMIT 1`, d.TrackID, d.Country, d.Locale, id).Scan(&v)
	if errors.Is(e, pgx.ErrNoRows) {
		return json.RawMessage(`{"state":"none"}`), nil
	}
	return v, e
}

// Summarize a page of measurements in one query. Unknown, absent and
// successful empty results have distinct representations.
func MeasurementPage(ctx context.Context, db jobs.CommandDB, ids []int64, app int64) (map[string]json.RawMessage, error) {
	var out map[string]json.RawMessage
	e := db.QueryRow(ctx, `SELECT coalesce(json_object_agg(v.run_id,v),'{}') FROM (
 SELECT r.id AS run_id,w.id AS watch_id,w.term,w.country,w.locale,r.state,h.received_at AS observed_at,
 r.retry_at,r.reuse_until,r.result_count,r.auto_lookup,w.active,w.next_at,w.interval_seconds,
 CASE WHEN r.state<>'done' THEN 'unmeasured' WHEN r.result_count=0 THEN 'empty' WHEN $2::bigint=0 THEN 'measured'
 WHEN rank.position IS NULL THEN 'not_ranked' ELSE 'ranked' END AS outcome,rank.position,
 kd.difficulty_score,`+popularityFields+`,
 EXISTS(SELECT FROM difficulty_pending WHERE run_id=r.id) AS scoring,
 (SELECT count(*) FROM search_subtitles l JOIN subtitle_requests q ON q.id=l.request_id
 WHERE l.run_id=r.id AND q.state IN ('queued','processing')) AS subtitle_jobs,
 CASE WHEN r.state<>'done' THEN (SELECT json_build_object('run_id',old.id,'observed_at',oh.received_at,'stale',true,'position',
 (SELECT min(position) FROM search_results WHERE run_id=old.id AND track_id=$2))
 FROM search_runs old JOIN http_responses oh ON oh.attempt_id=old.attempt_id WHERE old.watch_id=r.watch_id AND old.state='done'
 ORDER BY oh.received_at DESC,old.id DESC LIMIT 1) END AS previous
 FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
 LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id
 LEFT JOIN LATERAL (SELECT min(position) position FROM search_results WHERE run_id=r.id AND track_id=$2) rank ON true
 `+difficultyJoin+popularityJoin+` WHERE r.id=ANY($1::bigint[])) v`, ids, app).Scan(&out)
	return out, e
}

// ScoreAvailability only waits for Ads work containing one of these terms.
// The background scheduler being enabled is not a pending measurement.
func ScoreAvailability(ctx context.Context, db jobs.CommandDB, id string) (int, int, error) {
	var missing, pending int
	e := db.QueryRow(ctx, `WITH terms AS MATERIALIZED (
 SELECT w.country,w.term,w.keyword_key FROM mcp_operation_items i JOIN search_runs r ON r.id=i.target
 JOIN search_watches w ON w.id=r.watch_id WHERE i.operation_id=$1 AND i.kind='search' AND r.state='done'
 ), live AS MATERIALIZED (
 SELECT query->>'country' country,query->'terms' words FROM ads_runs
 WHERE query ? 'terms' AND ((state='fetching' AND resume_at>now()) OR state='processing')
 )
 SELECT count(*) FILTER(WHERE pop.score IS NULL),
 count(*) FILTER(WHERE pop.score IS NULL AND EXISTS(SELECT FROM live WHERE country=w.country AND words ? regexp_replace(btrim(w.term),'\s+',' ','g')))
 FROM terms w `+popularityJoin, id).Scan(&missing, &pending)
	return missing, pending, e
}
