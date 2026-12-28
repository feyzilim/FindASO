package search

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/jobs"
)

// Start, parsing and manual operations all claim the canonical watch first.
func lockWatchForRun(ctx context.Context, tx pgx.Tx, id int64) (int64, error) {
	var watch int64
	err := tx.QueryRow(ctx, `SELECT w.id FROM search_runs r JOIN search_watches old ON old.id=r.watch_id
        JOIN search_watches w ON w.id=coalesce(old.alias_of,old.id) WHERE r.id=$1 FOR UPDATE OF w`, id).Scan(&watch)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("search run %d not found", id)
	}
	return watch, err
}

// Cancel only the named measurement. Keep its calendar and any archived
// responses, including earlier HTTP errors from a snoozed fetch.
func (s *Service) Cancel(ctx context.Context, id int64) (jobs.Result, error) {
	return s.CancelIn(ctx, s.pool, id)
}

func (s *Service) CancelIn(ctx context.Context, db jobs.CommandDB, id int64) (jobs.Result, error) {
	out := jobs.Result{Kind: "search", RunID: id, Action: "cancelled", State: "cancelled"}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		watch, err := lockWatchForRun(ctx, tx, id)
		if err != nil {
			return err
		}
		var state string
		var jobID *int64
		if err = tx.QueryRow(ctx, "SELECT state,job_id FROM search_runs WHERE id=$1 FOR UPDATE", id).Scan(&state, &jobID); err != nil {
			return err
		}
		if state == "cancelled" {
			return nil
		}
		if err = jobs.CancelPending(ctx, tx, s.jobs, "search", state, id, jobID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE search_runs SET state='cancelled',cancelled_at=clock_timestamp(),retry_at=NULL WHERE id=$1`, id); err != nil {
			return err
		}
		// A tick already due should not immediately recreate the cancelled run.
		_, err = tx.Exec(ctx, `UPDATE search_watches SET next_at=clock_timestamp()+make_interval(secs=>interval_seconds)
             WHERE id=$1 AND active AND next_at<=clock_timestamp()`, watch)
		return err
	})
	if err != nil {
		return jobs.Result{}, err
	}
	return out, nil
}

// Retry never resets an HTTP attempt counter. A new request is a new run
// with its own River job and a unique link back to the failed run.
func (s *Service) Retry(ctx context.Context, id int64) (jobs.Result, error) {
	return s.RetryIn(ctx, s.pool, id)
}

func (s *Service) RetryIn(ctx context.Context, db jobs.CommandDB, id int64) (jobs.Result, error) {
	out := jobs.Result{Kind: "search", OriginalRunID: id}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		watch, err := lockWatchForRun(ctx, tx, id)
		if err != nil {
			return err
		}
		var state, requested, lang, term string
		var lookup, archived bool
		err = tx.QueryRow(ctx, `SELECT r.state,w.term,coalesce(r.requested_locale,''),coalesce(l.search_lang,''),r.auto_lookup,
                coalesce(h.status=200 AND h.error_message='',false)
            FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
            LEFT JOIN apple_storefront_locales l ON l.country=w.country AND l.locale=w.locale
            LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id
            WHERE r.id=$1 FOR UPDATE OF r`, id).Scan(&state, &term, &requested, &lang, &lookup, &archived)
		if err != nil {
			return err
		}
		if state != "failed" && state != "invalid" {
			return fmt.Errorf("search run %d is %s, expected failed or invalid", id, state)
		}
		if lang == "" {
			return errors.New("cannot retry an unsupported storefront")
		}
		if err = markWatchSource(ctx, tx, watch, "manual"); err != nil {
			return err
		}
		// Repeated commands return the same child even after it finishes.
		err = tx.QueryRow(ctx, "SELECT id,state FROM search_runs WHERE retry_of=$1", id).Scan(&out.RunID, &out.State)
		if err == nil {
			out.Action = "existing"
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		// Respect a newer live job or cache entry. Do not change that run's
		// Lookup preference based on an older failed measurement.
		err = tx.QueryRow(ctx, `SELECT r.id,r.state FROM search_runs r JOIN search_watches w ON r.watch_id=w.id
            WHERE coalesce(w.alias_of,w.id)=$1 AND (r.state IN ('queued','processing') OR
              (r.state='done' AND r.reuse_until>statement_timestamp() AND NOT $2::bool))
            ORDER BY r.scheduled_at DESC,r.id DESC LIMIT 1`, watch, state == "failed" && archived).Scan(&out.RunID, &out.State)
		if err == nil {
			if state == "failed" && archived {
				return errors.New("another search is pending, retry archived processing after it finishes")
			}
			out.Action = "existing"
			if out.State == "queued" {
				return jobs.PromoteSearch(ctx, tx, out.RunID)
			}
			return jobs.SearchOwner.Share(ctx, tx, out.RunID)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		if state == "failed" && archived {
			// A parse worker stopped after successful archival. Continue
			// locally, preserving the original receipt time and identity.
			out.RunID, out.Action, out.State = id, "reprocess", "processing"
			if _, err = tx.Exec(ctx, `UPDATE search_runs SET state='processing',retry_at=NULL WHERE id=$1`, id); err != nil {
				return err
			}
			return s.linkJob(ctx, tx, id, parseArgs{RunID: id}, "parse")
		}

		// An invalid payload or a failed fetch needs a fresh request. The
		// normal fetch worker applies disk, global rate and cooldown checks.
		if !apple.HasMinKeywordLength(term) {
			return apple.ErrShortKeyword
		}
		out.Action, out.State = "requeued", "queued"
		err = tx.QueryRow(ctx, `INSERT INTO search_runs(watch_id,scheduled_at,requested_locale,language,result_limit,auto_lookup,retry_of)
             VALUES($1,clock_timestamp(),$2,$3,$4,$5,$6) RETURNING id`,
			watch, requested, lang, apple.MaxResults, lookup, id).Scan(&out.RunID)
		if err != nil {
			return err
		}
		return s.linkJob(ctx, tx, out.RunID, fetchArgs{RunID: out.RunID}, "fetch")
	})
	if err != nil {
		return jobs.Result{}, err
	}
	return out, nil
}
