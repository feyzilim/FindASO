package catalog

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
)

type request struct {
	query  apple.LookupQuery
	id     int64
	number int
}

// Each queued batch owns its targets until processing finishes. Lock the run
// only for the reservation, never while the HTTP request is in flight.
func (s *Service) begin(ctx context.Context, runID int64) (request, time.Duration, error) {
	var req request
	var wait time.Duration
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var state string
		var seconds float64
		err := tx.QueryRow(ctx, `SELECT state, ids, country, locale, language,
			coalesce(extract(epoch FROM retry_at-clock_timestamp()),0)::float8
			FROM lookup_runs WHERE id=$1 FOR UPDATE`, runID).
			Scan(&state, &req.query.IDs, &req.query.Country, &req.query.Locale, &req.query.Language, &seconds)
		if err != nil || state != "queued" {
			return err
		}
		if seconds > 0 {
			wait = time.Duration(seconds*float64(time.Second)) + time.Millisecond
			return nil
		}
		req.query, err = req.query.Resolve()
		if err != nil {
			return s.finish(ctx, tx, runID, "failed", "invalid lookup parameters", nil, nil)
		}
		if err = tx.QueryRow(ctx, "SELECT count(*)+1 FROM http_attempts WHERE lookup_run_id=$1", runID).Scan(&req.number); err != nil {
			return err
		}
		if req.number > archive.MaxAppleAttempts {
			return s.finish(ctx, tx, runID, "failed", "attempt limit reached", nil, nil)
		}
		if err = s.splitLoopBatch(ctx, tx, runID, &req.query); err != nil {
			return err
		}
		only, err := jobs.LookupOwner.LoopOnly(ctx, tx, runID)
		if err != nil {
			return err
		}
		if only {
			wait, err = apple.ReserveLoopJob(ctx, tx, "lookup_runs", runID, req.query.Country, req.query.Locale, "lookup_fetch")
		} else {
			wait, err = apple.Reserve(ctx, tx)
		}
		if err != nil || wait > 0 {
			return err
		}
		req.id, err = archive.BeginLookup(ctx, tx, runID, req.query.URL())
		if err != nil {
			return err
		}
		// A second delivery must wait for the original request and its save.
		_, err = tx.Exec(ctx, `UPDATE lookup_runs SET language=$2,
			retry_at=clock_timestamp()+interval '1 minute' WHERE id=$1`, runID, req.query.Language)
		return err
	})
	return req, wait, err
}

func (s *Service) fetch(ctx context.Context, runID int64) (time.Duration, error) {
	req, wait, err := s.begin(ctx, runID)
	if err != nil || req.id == 0 {
		return wait, err
	}
	resp, fetchErr := s.apple.Lookup(ctx, req.query)
	return archive.PersistApple(ctx, "lookup", runID, req.id, resp, fetchErr,
		func(ctx context.Context, rec archive.Response, transient bool, delay time.Duration) (time.Duration, error) {
			return s.save(ctx, runID, req, rec, transient, delay)
		})
}

func (s *Service) save(ctx context.Context, runID int64, req request, rec archive.Response, transient bool, serverDelay time.Duration) (time.Duration, error) {
	var wait time.Duration
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var state string
		var remaining float64
		if err := tx.QueryRow(ctx, `SELECT state,coalesce(extract(epoch FROM retry_at-clock_timestamp()),0)::float8
			FROM lookup_runs WHERE id=$1 FOR UPDATE`, runID).Scan(&state, &remaining); err != nil {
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
			_, err := tx.Exec(ctx, `UPDATE lookup_runs SET retry_at=clock_timestamp()+make_interval(secs=>$2),
				error_message=$3 WHERE id=$1`, runID, retry.Seconds(), rec.ErrorMessage)
			return err
		}
		if rec.ErrorMessage != "" {
			return s.finish(ctx, tx, runID, "failed", rec.ErrorMessage, &req.id, nil)
		}
		if _, err := tx.Exec(ctx, `UPDATE lookup_runs SET state='processing',attempt_id=$2,error_message='',
			retry_at=NULL,reuse_until=greatest($3::timestamptz,$4::timestamptz) WHERE id=$1`,
			runID, req.id, rec.ReceivedAt.Add(MinInterval), rec.FreshUntil); err != nil {
			return err
		}
		return s.linkJob(ctx, tx, runID, true)
	})
	return wait, err
}
