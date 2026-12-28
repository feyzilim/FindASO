package search

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Source membership and popularity are frozen. Valid Search observations
// are live so a new positive response immediately supersedes a prior zero.
func (r *loopRound) refreshBlocks(ctx context.Context, tx pgx.Tx) (bool, error) {
	tag, err := tx.Exec(ctx, `UPDATE loop_blocks b SET released_at=clock_timestamp()
      WHERE b.round_id=$1 AND b.released_at IS NULL AND (b.blocked_until<=now() OR b.run_id<>(
        SELECT run_id FROM loop_search_inputs WHERE country=$2 AND locale=$3 AND keyword_key=b.keyword_key AND valid
        ORDER BY observed_at DESC,attempt_id DESC LIMIT 1))`, r.id, r.country, r.locale)
	if err != nil {
		return false, err
	}
	released := tag.RowsAffected() > 0
	if released {
		r.rescan = true
	}
	tag, err = tx.Exec(ctx, `INSERT INTO loop_blocks(round_id,keyword_key,run_id,blocked_until)
        SELECT $1,z.keyword_key,z.run_id,z.blocked_until FROM loop_search_inputs z
        WHERE z.country=$2 AND z.locale=$3 AND z.result_count=0 AND z.blocked_until>now()
        AND NOT EXISTS (SELECT FROM loop_search_inputs v WHERE v.country=$2 AND v.locale=$3
          AND v.keyword_key=z.keyword_key AND v.valid AND (v.observed_at,v.attempt_id)>(z.observed_at,z.attempt_id))
        ON CONFLICT DO NOTHING`, r.id, r.country, r.locale)
	return released || tag.RowsAffected() > 0, err
}

type loopEntry struct {
	Key    string        `json:"key"`
	Term   string        `json:"term"`
	Depth  int           `json:"depth"`
	Origin LoopCandidate `json:"origin"`
}

// Never adjust the watch, its visibility, its schedule or the original
// ranking. A stale empty history record alone must not create new work.
const loopDecisions = `, decisions AS (
    SELECT p.*,
      CASE WHEN ev.result_count>0 THEN 'reused'
           WHEN ev.blocked_until>now() THEN 'zero'
           WHEN p.depth=0 AND ev.valid THEN 'expired'
           WHEN p.depth=0 THEN 'failed'
           WHEN active.id IS NOT NULL THEN 'shared'
           WHEN p.previous='shared' AND old.state='cancelled' AND old.error_message='superseded by loop evidence' THEN 'ready'
           WHEN p.previous='shared' AND old.state IN ('failed','invalid','cancelled') THEN 'failed'
           ELSE 'ready' END AS decision,
      ev.run_id AS evidence,ev.blocked_until,active.id AS shared_id
    FROM page p
    LEFT JOIN LATERAL (
      SELECT valid,run_id,result_count,blocked_until FROM loop_search_inputs
      WHERE country=$2 AND locale=$3 AND keyword_key=p.key
      ORDER BY valid DESC,observed_at DESC,attempt_id DESC LIMIT 1
    ) ev ON true
    LEFT JOIN LATERAL (
      SELECT sr.id FROM search_watches w
      JOIN search_watches ow ON coalesce(ow.alias_of,ow.id)=w.id
      JOIN search_runs sr ON sr.watch_id=ow.id
      WHERE w.country=$2 AND w.locale=$3 AND w.keyword_key=p.key AND w.alias_of IS NULL
        AND sr.state IN ('queued','processing') ORDER BY sr.id DESC LIMIT 1
    ) active ON true
    LEFT JOIN search_runs old ON old.id=p.old_run
), resolved AS (
    SELECT d.*,
      CASE decision WHEN 'ready' THEN 'loop' WHEN 'shared' THEN CASE WHEN EXISTS (
              SELECT FROM loop_requests o WHERE o.search_id=shared_id AND o.shared_at IS NULL
           ) THEN 'loop' ELSE 'shared' END ELSE 'archive' END AS ownership,
      CASE decision WHEN 'shared' THEN shared_id WHEN 'ready' THEN NULL
           WHEN 'failed' THEN coalesce(old_run,evidence) ELSE evidence END AS ref,
      CASE WHEN decision='zero' THEN blocked_until END AS until_at
    FROM decisions d
) `

func (r *loopRound) store(ctx context.Context, tx pgx.Tx, page []loopEntry, historical bool) error {
	if len(page) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `WITH page AS (
        SELECT x.*,NULL::text AS previous,NULL::bigint AS old_run
        FROM ROWS FROM(jsonb_to_recordset($4::jsonb) AS (key text,term text,depth integer,origin jsonb)) WITH ORDINALITY AS x(key,term,depth,origin,ord)
    )`+loopDecisions+`
    INSERT INTO loop_candidates(round_id,keyword_key,term,depth,origin,historical,state,owner,run_id,retry_at)
    SELECT $1,key,term,depth,origin,$5,decision,ownership,ref,until_at FROM resolved
    ORDER BY ord
    ON CONFLICT(round_id,keyword_key) DO UPDATE SET
      depth=excluded.depth,origin=excluded.origin,state=excluded.state,owner=excluded.owner,
      run_id=excluded.run_id,retry_at=excluded.retry_at
    WHERE (loop_candidates.depth=0 OR loop_candidates.state='deferred') AND excluded.depth>0`, r.id, r.country, r.locale, page, historical)
	if err != nil || historical {
		return err
	}
	// Publish generated terms even when the original storefront has a stored
	// observation. Reuse the phrase, never its rank, in another storefront.
	_, err = tx.Exec(ctx, `WITH generated AS MATERIALIZED (
 SELECT d.id AS discovery,m.pass,c.* FROM discoveries d JOIN discovery_markets m ON m.discovery_id=d.id AND m.ordinal=d.focus
 JOIN loop_candidates c ON c.round_id=$1 AND c.keyword_key IN (SELECT x->>'key' FROM jsonb_array_elements($4::jsonb) x)
 WHERE d.track_id IS NULL AND d.state IN ('running','waiting') AND (m.country,m.locale)=($2,$3) AND c.depth>0
 ), phrases AS (
 INSERT INTO discovery_terms(app,locale,keyword_key,term,words,source,priority,source_country,origin)
 SELECT 0,$3,keyword_key,term,ARRAY(SELECT jsonb_array_elements_text(origin->'words')),coalesce(origin->>'source','loop'),depth,$2,$1
 FROM generated ORDER BY id ON CONFLICT DO NOTHING)
 INSERT INTO discovery_hits(discovery_id,run_id,country,locale,pass,source,words,fresh)
 SELECT discovery,run_id,$2,$3,pass,coalesce(origin->>'source','loop'),ARRAY(SELECT jsonb_array_elements_text(origin->'words')),false
 FROM generated WHERE state IN ('reused','zero') AND run_id IS NOT NULL ON CONFLICT DO NOTHING`, r.id, r.country, r.locale, page)
	return err
}

func (r *loopRound) reconcile(ctx context.Context, tx pgx.Tx, changed bool) error {
	_, err := tx.Exec(ctx, `WITH page AS (
        SELECT id,keyword_key AS key,depth,state AS previous,run_id AS old_run FROM loop_candidates
        WHERE round_id=$1 AND (state IN ('ready','shared') OR ($4 AND state IN ('expired','zero','reused')))
    )`+loopDecisions+`
    UPDATE loop_candidates c SET state=d.decision,owner=d.ownership,run_id=d.ref,retry_at=d.until_at
    FROM resolved d WHERE c.id=d.id AND (c.state,c.owner,c.run_id,c.retry_at) IS DISTINCT FROM
        (d.decision,d.ownership,d.ref,d.until_at)`, r.id, r.country, r.locale, changed)
	return err
}

// Resolve both Ads sources with the same order as popularityJoin, restricted
// to runs visible at the start of this round. An unscored term stays unknown.
const loopScores = `WITH reports AS (
  SELECT DISTINCT ON (p.keyword_key) p.keyword_key,p.term,p.month,p.score,0 AS priority
  FROM loop_score_sources s JOIN ads_popularity p ON p.run_id=s.ads_run_id
  JOIN ads_runs a ON a.id=p.run_id JOIN http_responses h ON h.attempt_id=a.attempt_id
  WHERE s.round_id=$1 AND p.country=$2
  ORDER BY p.keyword_key,p.month DESC,h.received_at DESC,h.attempt_id DESC,p.row_number
), terms AS (
  SELECT DISTINCT ON (k.keyword_key) k.keyword_key,k.term,
    to_char(k.observed_at AT TIME ZONE 'UTC','YYYY-MM') AS month,k.score,1 AS priority
  FROM loop_score_sources s JOIN ads_keyword_popularity k ON k.run_id=s.ads_run_id
  WHERE s.round_id=$1 AND k.country=$2
  ORDER BY k.keyword_key,k.observed_at DESC,k.run_id DESC,k.row_number
), best AS (
  SELECT DISTINCT ON (keyword_key) keyword_key,term,score FROM
  (SELECT * FROM reports UNION ALL SELECT * FROM terms) combined
  ORDER BY keyword_key,month DESC,(score IS NULL),priority
) SELECT term,score FROM best WHERE score IS NOT NULL AND char_length(term)<=30`

func (r *loopRound) load(ctx context.Context, tx pgx.Tx) (*LoopGenerator, error) {
	// The intake is frozen. A search-only round needs no historical tokens
	// unless a released block requires us to revisit unchanged applications.
	if !r.rescan {
		var hasChanges bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM loop_documents
            WHERE country=$1 AND locale=$2 AND generation=$3)`, r.country, r.locale, r.generation).Scan(&hasChanges)
		if err != nil || !hasChanges {
			return nil, err
		}
	}
	src := LoopInput{Country: r.country, Locale: r.locale, Scores: map[string]int{}}
	changed := map[int64]bool{}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (track_id) track_id,generation,tokens FROM loop_documents
        WHERE country=$1 AND locale=$2 AND generation<=$3 ORDER BY track_id,generation DESC`, r.country, r.locale, r.generation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		a := LoopApp{stored: new(loopTokens)}
		var gen int64
		if err = rows.Scan(&a.ID, &gen, a.stored); err != nil {
			return nil, err
		}
		if gen == r.generation {
			changed[a.ID] = true
		}
		src.Apps = append(src.Apps, a)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(src.Apps) == 0 {
		return nil, nil
	}
	zeros, err := tx.Query(ctx, `SELECT keyword_key FROM loop_blocks WHERE round_id=$1 AND released_at IS NULL ORDER BY keyword_key`, r.id)
	if err != nil {
		return nil, err
	}
	src.Zeros, err = pgx.CollectRows(zeros, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	scores, err := tx.Query(ctx, loopScores, r.id, r.country)
	if err != nil {
		return nil, err
	}
	defer scores.Close()
	for scores.Next() {
		var term string
		var score int
		if err = scores.Scan(&term, &score); err != nil {
			return nil, err
		}
		src.Scores[term] = score
	}
	if err = scores.Err(); err != nil {
		return nil, err
	}
	g, err := NewLoopGenerator(src)
	if err == nil && !r.rescan && r.generation > 1 {
		g.changed = changed
	}
	return g, err
}
