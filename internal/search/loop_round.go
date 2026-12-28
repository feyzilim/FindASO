package search

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/catalog"
)

const loopWindow = 500

type loopRound struct {
	id, generation, track                       int64
	detailed                                    bool
	country, locale, phase, after, cursor, wait string
	depth, visits                               int
	exhausted, rescan                           bool
}

func loopMarket(country, locale string) (apple.Query, error) {
	return (apple.Query{Country: country, Locale: locale, Term: "loop"}).Resolve()
}

// A zero can survive intermediate rounds with no new app text. Follow its
// original evidence, even when the immediate prior round had no such word.
const loopIncoming = `((NOT (SELECT enabled FROM loop_settings)) AND EXISTS(SELECT FROM catalog_loop_inputs
        WHERE country=m.country AND locale=m.locale AND generation=m.intake))
        OR EXISTS(SELECT FROM loop_ready_sources WHERE country=m.country AND locale=m.locale AND generation=m.intake)
        OR EXISTS(SELECT FROM loop_search_inputs WHERE country=m.country AND locale=m.locale AND generation=m.intake)
        OR EXISTS(SELECT FROM loop_rounds prev JOIN loop_blocks b ON b.round_id=prev.id
            WHERE prev.country=m.country AND prev.locale=m.locale AND prev.generation=m.intake-1
              AND prev.completed_at IS NOT NULL AND b.released_at IS NULL AND b.blocked_until<=now()
              AND EXISTS(SELECT FROM loop_candidates c JOIN loop_rounds initial ON initial.id=c.round_id
                 WHERE initial.country=m.country AND initial.locale=m.locale AND c.keyword_key=b.keyword_key AND c.depth>0))`

// The market lock is never held while reading descriptions or generating
// combinations. Once intake is incremented the old source links are frozen.
func openLoop(ctx context.Context, tx pgx.Tx, q apple.Query) (int64, error) {
	var ready bool
	if err := tx.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM loop_backfill WHERE NOT done)").Scan(&ready); err != nil {
		return 0, err
	}
	if !ready {
		return 0, errors.New("initial scan unfinished: run loop sync")
	}
	var gen, id int64
	if err := tx.QueryRow(ctx, `SELECT intake FROM loop_markets WHERE country=$1 AND locale=$2 FOR UPDATE`, q.Country, q.Locale).Scan(&gen); err != nil {
		return 0, err
	}
	err := tx.QueryRow(ctx, `SELECT id FROM loop_rounds WHERE country=$1 AND locale=$2 AND completed_at IS NULL`, q.Country, q.Locale).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	var dirty bool
	err = tx.QueryRow(ctx, `SELECT `+loopIncoming+` FROM loop_markets m WHERE m.country=$1 AND m.locale=$2`, q.Country, q.Locale).Scan(&dirty)
	if err != nil || !dirty {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `UPDATE loop_markets SET intake=intake+1 WHERE country=$1 AND locale=$2`, q.Country, q.Locale); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO loop_rounds(country,locale,generation,detailed) SELECT $1,$2,$3,enabled FROM loop_settings RETURNING id`, q.Country, q.Locale, gen).Scan(&id)
	if err != nil {
		return 0, err
	}
	// Record finalized report IDs, not an ID ceiling. A lower-numbered
	// unfinished report must not change the order after a restart.
	_, err = tx.Exec(ctx, `INSERT INTO loop_score_sources SELECT $1,id FROM ads_runs
        WHERE state='done' AND query->>'country'=$2`, id, q.Country)
	return id, err
}

type loopSession struct {
	generator *LoopGenerator
	revision  int64
}

// Offline staging still works when paused. During live discovery a CLI
// step cannot advance a parked market or attribute work to the wrong scope.
func checkStepMarket(ctx context.Context, tx pgx.Tx, q apple.Query) error {
	var allowed bool
	if err := tx.QueryRow(ctx, `SELECT NOT enabled OR target_country IS NULL OR (target_country,target_locale)=($1,$2)
        FROM loop_settings FOR SHARE`, q.Country, q.Locale).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return ErrLoopTarget
	}
	return nil
}

// AdvanceLoop is an explicit local staging command. It has neither an
// Apple client nor a River client and does not enable the live scheduler.
func AdvanceLoop(ctx context.Context, p *pgxpool.Pool, country, locale string, pages, batch int) (LoopStatus, error) {
	if pages < 1 || pages > 1000 || batch < 1 || batch > 100 {
		return LoopStatus{}, errors.New("expected --pages 1..1000 and --batch 1..100")
	}
	q, err := loopMarket(country, locale)
	if err != nil {
		return LoopStatus{}, err
	}
	var id int64
	err = writeLoopPage(ctx, p, func(tx pgx.Tx) error {
		if err := checkStepMarket(ctx, tx, q); err != nil {
			return err
		}
		var e error
		id, e = openLoop(ctx, tx, q)
		return e
	})
	if err != nil {
		return LoopStatus{}, err
	}
	var session loopSession
	for i := 0; i < pages && id != 0; i++ {
		var stop bool
		err = writeLoopPage(ctx, p, func(tx pgx.Tx) error {
			var e error
			stop, e = session.step(ctx, tx, id, batch)
			if e != nil {
				return e
			}
			return checkStepMarket(ctx, tx, q)
		})
		if err != nil {
			return LoopStatus{}, err
		}
		if stop {
			break
		}
	}
	// The write path reports its cursor without measuring the next intake.
	return readLoop(ctx, p, q.Country, q.Locale, 0, 0, false)
}

// Serialize the position and the page in one transaction. Interrupted
// transactions advance neither. Reacquire progress for each page even when
// the caller retains an in-memory index between pages.
func (s *loopSession) step(ctx context.Context, tx pgx.Tx, id int64, batch int) (bool, error) {
	r := loopRound{id: id}
	var parser string
	var revision int64
	err := tx.QueryRow(ctx, `SELECT country,locale,generation,parser,phase,after_track,after_key,cursor,depth,exhausted,rescan,revision,detailed
        FROM loop_rounds WHERE id=$1 FOR UPDATE`, id).Scan(&r.country, &r.locale, &r.generation, &parser, &r.phase, &r.track, &r.after, &r.cursor, &r.depth, &r.exhausted, &r.rescan, &revision, &r.detailed)
	if err != nil {
		return false, err
	}
	if parser != "loop-v1" {
		return false, errors.New("incompatible loop parser")
	}
	if revision != s.revision {
		s.generator = nil
	}
	switch r.phase {
	case "complete":
		return true, nil
	case "apps":
		err = r.documents(ctx, tx, batch)
	case "history":
		err = r.history(ctx, tx, batch)
	case "generate":
		err = s.generate(ctx, tx, &r, batch)
	}
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE loop_rounds SET phase=$2,after_track=$3,after_key=$4,cursor=$5,depth=$6,
        exhausted=$7,rescan=$8,inspected=inspected+$9,wait_reason=$10,revision=revision+1,
        updated_at=clock_timestamp(),completed_at=CASE WHEN $2='complete' THEN clock_timestamp() END WHERE id=$1`,
		id, r.phase, r.track, r.after, r.cursor, r.depth, r.exhausted, r.rescan, r.visits, r.wait)
	s.revision = revision + 1
	return r.phase == "complete" || r.wait != "", err
}

func (r *loopRound) documents(ctx context.Context, tx pgx.Tx, batch int) error {
	sources := catalog.LoopSources
	if r.detailed {
		sources = catalog.ReadyLoopSources
	}
	docs, last, err := sources(ctx, tx, r.country, r.locale, r.generation, r.track, batch)
	if err != nil {
		return err
	}
	if r.track == last {
		r.phase = "history"
		return nil
	}
	q := &pgx.Batch{}
	for _, a := range docs {
		tokens := loopTokens{loopRuns(a.Title, r.locale), loopRuns(a.Subtitle, r.locale), loopRuns(a.Description, r.locale)}
		q.Queue(`INSERT INTO loop_documents(country,locale,generation,track_id,attempt_id,subtitle_id,tokens)
         SELECT $1,$2,$3,$4,$5,$6,$7::jsonb WHERE $7::jsonb IS DISTINCT FROM
         (SELECT tokens FROM loop_documents WHERE country=$1 AND locale=$2 AND track_id=$4 AND generation<$3
          ORDER BY generation DESC LIMIT 1)`, r.country, r.locale, r.generation, a.ID, a.Attempt, a.SubtitleID, tokens)
	}
	r.track = last
	if q.Len() == 0 {
		return nil
	}
	return tx.SendBatch(ctx, q).Close()
}

func (r *loopRound) history(ctx context.Context, tx pgx.Tx, batch int) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (keyword_key) keyword_key,term FROM loop_search_inputs
        WHERE country=$1 AND locale=$2 AND generation=$3 AND keyword_key>$4
        ORDER BY keyword_key,observed_at DESC,attempt_id DESC LIMIT $5`, r.country, r.locale, r.generation, r.after, batch)
	if err != nil {
		return err
	}
	defer rows.Close()
	var page []loopEntry
	for rows.Next() {
		var e loopEntry
		if err = rows.Scan(&e.Key, &e.Term); err != nil {
			return err
		}
		r.after = e.Key
		e.Origin = LoopCandidate{Term: e.Term, Source: "history"}
		page = append(page, e)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(page) < batch {
		r.phase = "generate"
		// Import previous evidence once, so a later positive (or expiry)
		// reopens branches even when not a single word changed.
		if _, err = tx.Exec(ctx, `INSERT INTO loop_blocks(round_id,keyword_key,run_id,blocked_until)
            SELECT $1,b.keyword_key,b.run_id,b.blocked_until FROM loop_rounds prev
            JOIN loop_blocks b ON b.round_id=prev.id AND b.released_at IS NULL
            WHERE prev.country=$2 AND prev.locale=$3 AND prev.generation=$4`, r.id, r.country, r.locale, r.generation-1); err != nil {
			return err
		}
	}
	return r.store(ctx, tx, page, true)
}

func (s *loopSession) generate(ctx context.Context, tx pgx.Tx, r *loopRound, batch int) error {
	changed, err := r.refreshBlocks(ctx, tx)
	if err != nil {
		return err
	}
	if changed {
		s.generator = nil
		r.cursor, r.depth, r.exhausted = "", 1, false
	}
	if err = r.reconcile(ctx, tx, changed || r.cursor == "" && !r.exhausted); err != nil {
		return err
	}
	if changed {
		// The frozen generator will validate these routes again. Do not
		// let old combinations consume the ready window or delay a barrier.
		if _, err = tx.Exec(ctx, `UPDATE loop_candidates SET state='deferred'
           WHERE round_id=$1 AND depth>0 AND state IN ('ready','shared')`, r.id); err != nil {
			return err
		}
	}
	pending, err := r.barrier(ctx, tx)
	if err != nil || r.wait != "" || r.exhausted {
		return err
	}
	if s.generator == nil {
		s.generator, err = r.load(ctx, tx)
		if err != nil {
			return err
		}
	}
	if s.generator == nil {
		r.exhausted = true
	} else {
		b, err := s.generator.next(ctx, r.cursor, min(batch, loopWindow-pending), 5000, 100*time.Millisecond, true)
		if err != nil {
			return err
		}
		page := make([]loopEntry, 0, len(b.Candidates))
		for _, c := range b.Candidates {
			page = append(page, loopEntry{Key: apple.KeywordKey(c.Term), Term: c.Term, Depth: len(c.Words), Origin: c})
		}
		if err = r.store(ctx, tx, page, false); err != nil {
			return err
		}
		r.visits, r.cursor, r.exhausted = b.Inspected, b.Cursor, b.Done
		if !b.Done {
			cur, err := s.generator.resume(b.Cursor)
			if err != nil {
				return err
			}
			r.depth = cur.Depth
		}
	}
	_, err = r.barrier(ctx, tx)
	return err
}

func (r *loopRound) barrier(ctx context.Context, tx pgx.Tx) (int, error) {
	var n, depth int
	err := tx.QueryRow(ctx, `SELECT count(*),coalesce(min(depth),0) FROM loop_candidates WHERE round_id=$1 AND state IN ('ready','shared')`, r.id).Scan(&n, &depth)
	if err != nil {
		return 0, err
	}
	switch {
	case n >= loopWindow:
		r.wait = "window"
	case n > 0 && (r.exhausted || depth < r.depth):
		r.wait = "results"
	case r.exhausted:
		// Late metadata is published into the next intake. Only searches
		// can hold the word-count barrier or delay a round boundary.
		r.phase = "complete"
	}
	return n, nil
}
