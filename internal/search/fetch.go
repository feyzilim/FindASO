package search

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
)

const maxAttempts = archive.MaxAppleAttempts

type request struct {
	query  apple.Query
	id     int64
	number int
}

func (s *Service) begin(ctx context.Context, runID int64) (request, time.Duration, error) {
	var req request
	var wait time.Duration
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var state string
		var seconds float64
		var owner int64
		err := tx.QueryRow(ctx, `SELECT r.state,coalesce(w.alias_of,w.id),w.term,w.country,coalesce(w.locale,''),coalesce(r.language,''),
        coalesce(extract(epoch FROM r.retry_at-clock_timestamp()),0)::float8
        FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
        WHERE r.id=$1 FOR UPDATE OF r`, runID).Scan(&state, &owner, &req.query.Term, &req.query.Country, &req.query.Locale, &req.query.Language, &seconds)
		if err != nil || state != "queued" {
			return err
		}
		if !apple.HasMinKeywordLength(req.query.Term) {
			// A queued job from an older version must not spend a quota slot.
			_, err = tx.Exec(ctx, "UPDATE search_runs SET state='cancelled',cancelled_at=clock_timestamp(),retry_at=NULL,error_message=$2 WHERE id=$1", runID, apple.ErrShortKeyword.Error())
			return err
		}
		if req.query.Locale == "" {
			_, err = tx.Exec(ctx, "UPDATE search_runs SET state='failed',error_message='unsupported legacy storefront' WHERE id=$1", runID)
			return err
		}
		if seconds > 0 {
			wait = time.Duration(seconds*float64(time.Second)) + time.Millisecond
			return nil
		}
		// Merged legacy watches or a replay can provide a usable observation
		// after this job was queued. Check again before taking a rate slot.
		var covered bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (
            SELECT FROM search_watches w JOIN search_runs r ON r.watch_id=w.id
            WHERE coalesce(w.alias_of,w.id)=$1 AND
            (r.state='processing' OR (r.state='done' AND r.reuse_until>statement_timestamp())))`, owner).Scan(&covered); err != nil {
			return err
		}
		if covered {
			_, err = tx.Exec(ctx, "UPDATE search_runs SET state='failed',error_message='superseded by existing observation' WHERE id=$1", runID)
			return err
		}
		req.query, err = req.query.Resolve()
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, "SELECT count(*)+1 FROM http_attempts WHERE run_id=$1", runID).Scan(&req.number); err != nil {
			return err
		}
		if req.number > maxAttempts {
			_, err = tx.Exec(ctx, "UPDATE search_runs SET state='failed',error_message='attempt limit reached' WHERE id=$1", runID)
			return err
		}
		only, err := jobs.SearchOwner.LoopOnly(ctx, tx, runID)
		if err != nil {
			return err
		}
		if only {
			// Replays can commit after admission. A prior positive has no
			// age limit for this caller. Regular joins keep their own TTL.
			if err = tx.QueryRow(ctx, loopCovered, req.query.Country, req.query.Locale, apple.KeywordKey(req.query.Term)).Scan(&covered); err != nil {
				return err
			}
			var words []string
			if err = tx.QueryRow(ctx, `SELECT coalesce((SELECT to_jsonb(words) FROM discovery_hits WHERE run_id=$1 AND words IS NOT NULL ORDER BY id DESC LIMIT 1),
                (SELECT origin->'words' FROM loop_candidates WHERE run_id=$1 AND depth>1 ORDER BY id DESC LIMIT 1))`, runID).Scan(&words); err != nil {
				return err
			}
			var blocked bool
			blocked, err = loopBlocked(ctx, tx, req.query, words)
			if err != nil {
				return err
			}
			if covered || blocked {
				_, err = tx.Exec(ctx, "UPDATE search_runs SET state='cancelled',cancelled_at=clock_timestamp(),retry_at=NULL,error_message='superseded by loop evidence' WHERE id=$1", runID)
				if err == nil {
					_, err = tx.Exec(ctx, "UPDATE discovery_seen SET retry_at=now() WHERE run_id=$1", runID)
				}
				return err
			}
			wait, err = apple.ReserveLoopJob(ctx, tx, "search_runs", runID, req.query.Country, req.query.Locale, "search_fetch")
		} else {
			wait, err = apple.Reserve(ctx, tx)
		}
		if err != nil || wait > 0 {
			return err
		}
		req.id, err = archive.Begin(ctx, tx, runID, req.query.URL())
		if err != nil {
			return err
		}
		// Retried jobs from an older binary may have a smaller planned limit.
		// Record the actual request depth while preserving prior attempt URLs.
		_, err = tx.Exec(ctx, "UPDATE search_runs SET language=$2,result_limit=$3,retry_at=clock_timestamp()+interval '1 minute' WHERE id=$1", runID, req.query.Language, apple.MaxResults)
		return err
	})
	return req, wait, err
}

func (s *Service) fetch(ctx context.Context, runID int64) (time.Duration, error) {
	req, wait, err := s.begin(ctx, runID)
	if err != nil || req.id == 0 {
		return wait, err
	}
	resp, fetchErr := s.apple.Fetch(ctx, req.query)
	return archive.PersistApple(ctx, "search", runID, req.id, resp, fetchErr,
		func(ctx context.Context, rec archive.Response, transient bool, delay time.Duration) (time.Duration, error) {
			return s.save(ctx, runID, req, rec, transient, delay)
		})
}

func (s *Service) save(ctx context.Context, runID int64, req request, rec archive.Response, transient bool, serverDelay time.Duration) (time.Duration, error) {
	var wait time.Duration
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var state string
		var remaining float64
		if err := tx.QueryRow(ctx, "SELECT state,coalesce(extract(epoch FROM retry_at-clock_timestamp()),0)::float8 FROM search_runs WHERE id=$1 FOR UPDATE", runID).Scan(&state, &remaining); err != nil {
			return err
		}
		inserted, retry, err := archive.SaveApple(ctx, tx, req.id, req.number, rec, transient, serverDelay)
		if err != nil || state != "queued" {
			return err
		}
		if !inserted {
			wait = max(time.Second, time.Duration(remaining*float64(time.Second)))
			return nil
		}
		if retry > 0 {
			wait = retry
			_, err := tx.Exec(ctx, `UPDATE search_runs SET retry_at=clock_timestamp()+make_interval(secs=>$2),error_message=$3 WHERE id=$1`, runID, retry.Seconds(), rec.ErrorMessage)
			return err
		}
		if rec.ErrorMessage != "" {
			_, err := tx.Exec(ctx, `UPDATE search_runs SET state='failed',attempt_id=$2,error_message=$3,retry_at=NULL WHERE id=$1`, runID, req.id, rec.ErrorMessage)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE search_runs SET state='processing',attempt_id=$2,error_message='',retry_at=NULL, reuse_until=greatest($3::timestamptz,$4::timestamptz) WHERE id=$1`, runID, req.id, rec.ReceivedAt.Add(MinInterval), rec.FreshUntil); err != nil {
			return err
		}
		return s.linkJob(ctx, tx, runID, parseArgs{RunID: runID}, "parse")
	})
	return wait, err
}
