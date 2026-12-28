package catalog

import (
	"context"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
)

// Customers of the same localized product share a physical request. The
// transaction advisory lock serializes only short, manual planning actions.
func RequestSubtitle(ctx context.Context, tx pgx.Tx, p apple.ProductPage, version string) (id int64, created bool, err error) {
	return requestSubtitle(ctx, tx, p, version, false, nil)
}

func RequestLoopSubtitle(ctx context.Context, tx pgx.Tx, p apple.ProductPage, version string, since *time.Time) (int64, bool, error) {
	return requestSubtitle(ctx, tx, p, version, true, since)
}

func requestSubtitle(ctx context.Context, tx pgx.Tx, p apple.ProductPage, version string, loop bool, since *time.Time) (id int64, created bool, err error) {
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7419324)"); err != nil {
		return
	}
	// A parser may be committing a fresh observation on an old parked
	// request. Wait for the active row first, then use a new READ COMMITTED
	// snapshot for the join so we cannot miss the just-published subtitle.
	err = tx.QueryRow(ctx, `SELECT id FROM subtitle_requests
        WHERE track_id=$1 AND country=$2 AND locale=$3 AND title=$4 AND version=$5
          AND state IN ('queued','processing')
        ORDER BY created_at DESC,id DESC LIMIT 1 FOR UPDATE`, p.ID, p.Country, p.Locale, p.Title, version).Scan(&id)
	if err == pgx.ErrNoRows {
		err = tx.QueryRow(ctx, `SELECT q.id FROM subtitle_requests q LEFT JOIN app_subtitles a ON a.request_id=q.id
        WHERE q.track_id=$1 AND q.country=$2 AND q.locale=$3 AND q.title=$4 AND q.version=$5
          AND q.state<>'cancelled' AND coalesce(a.observed_at,q.created_at)>now()-interval '24 hours'
          AND ($6::timestamptz IS NULL OR coalesce(a.observed_at,q.created_at)>=$6)
        ORDER BY q.created_at DESC,q.id DESC LIMIT 1 FOR UPDATE OF q`, p.ID, p.Country, p.Locale, p.Title, version, since).Scan(&id)
	}
	if err == nil {
		if !loop {
			err = jobs.SubtitleOwner.Share(ctx, tx, id)
		}
		return
	}
	if err != pgx.ErrNoRows {
		return
	}
	err = tx.QueryRow(ctx, `INSERT INTO subtitle_requests(track_id,country,locale,title,version,url)
        VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, p.ID, p.Country, p.Locale, p.Title, version, p.URL()).Scan(&id)
	if err == nil && loop {
		err = jobs.SubtitleOwner.MarkLoop(ctx, tx, id)
	}
	return id, true, err
}

func LinkSubtitleJob(ctx context.Context, tx pgx.Tx, id, job int64) error {
	_, err := tx.Exec(ctx, "UPDATE subtitle_requests SET job_id=$2 WHERE id=$1", id, job)
	return err
}

type PageAttempt struct {
	Page    apple.ProductPage
	Attempt int64
	Number  int
}

func (a *PageAttempt) Begin(ctx context.Context, tx pgx.Tx, id int64) (time.Duration, error) {
	var state, version string
	var remaining float64
	var expired bool
	p := &a.Page
	err := tx.QueryRow(ctx, `SELECT track_id,country,locale,title,url,state,version,
        coalesce(extract(epoch FROM retry_at-clock_timestamp()),0)::float8,created_at<now()-interval '24 hours'
        FROM subtitle_requests WHERE id=$1 FOR UPDATE`, id).Scan(&p.ID, &p.Country, &p.Locale, &p.Title, &p.Link, &state, &version, &remaining, &expired)
	if err != nil || state != "queued" {
		return 0, err
	}
	if remaining > 0 {
		return time.Duration(remaining*float64(time.Second)) + time.Millisecond, nil
	}
	var stale bool
	if err = tx.QueryRow(ctx, `SELECT count(*)+1,coalesce(min(started_at)<now()-interval '24 hours',false)
        FROM http_attempts WHERE subtitle_id=$1`, id).Scan(&a.Number, &stale); err != nil {
		return 0, err
	}
	// A parked loop job has no control over its first grant. Keep its ID
	// and retry window only while the current product still matches.
	if expired && !stale && a.Number <= archive.MaxAppleAttempts {
		var loop bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM loop_requests WHERE subtitle_id=$1)", id).Scan(&loop); err != nil {
			return 0, err
		}
		if loop {
			apps, err := InspectLoop(ctx, tx, []string{p.Country}, []string{p.Locale}, []int64{p.ID})
			if err != nil {
				return 0, err
			}
			if len(apps) == 1 && apps[0].Page.Title == p.Title && apps[0].Version == version {
				*p = apps[0].Page
				expired = false
			}
		}
	}
	if expired || a.Number > archive.MaxAppleAttempts || p.URL() == "" {
		_, err = tx.Exec(ctx, "UPDATE subtitle_requests SET state='failed' WHERE id=$1", id)
		return 0, err
	}
	only, err := jobs.SubtitleOwner.LoopOnly(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	var delay time.Duration
	if only {
		delay, err = apple.ReserveLoopJob(ctx, tx, "subtitle_requests", id, p.Country, p.Locale, "product_subtitle")
	} else {
		delay, err = apple.Reserve(ctx, tx)
	}
	if err != nil || delay > 0 {
		return delay, err
	}
	a.Attempt, err = archive.BeginSubtitle(ctx, tx, id, p.URL())
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, "UPDATE subtitle_requests SET retry_at=clock_timestamp()+interval '1 minute' WHERE id=$1", id)
	return 0, err
}

func (a PageAttempt) Save(ctx context.Context, tx pgx.Tx, id int64, rec archive.Response, transient bool, delay time.Duration) (bool, time.Duration, error) {
	var state string
	var latest int64
	var remaining float64
	err := tx.QueryRow(ctx, `SELECT state,
        coalesce(extract(epoch FROM retry_at-clock_timestamp()),0)::float8 FROM subtitle_requests WHERE id=$1 FOR UPDATE`, id).Scan(&state, &remaining)
	if err != nil {
		return false, 0, err
	}
	// After waiting for the parent lock use a fresh READ COMMITTED snapshot.
	if err = tx.QueryRow(ctx, "SELECT max(id) FROM http_attempts WHERE subtitle_id=$1", id).Scan(&latest); err != nil {
		return false, 0, err
	}
	inserted, retry, err := archive.SaveApple(ctx, tx, a.Attempt, a.Number, rec, transient, delay)
	if err != nil || state != "queued" || latest != a.Attempt {
		return false, 0, err
	}
	if !inserted {
		return false, max(time.Second, time.Duration(remaining*float64(time.Second))), nil
	}
	if retry > 0 {
		_, err = tx.Exec(ctx, "UPDATE subtitle_requests SET retry_at=clock_timestamp()+make_interval(secs=>$2) WHERE id=$1", id, retry.Seconds())
		return false, retry, err
	}
	state = "processing"
	if rec.ErrorMessage != "" {
		state = "failed"
	}
	_, err = tx.Exec(ctx, "UPDATE subtitle_requests SET state=$2,attempt_id=$3,retry_at=NULL WHERE id=$1", id, state, a.Attempt)
	return state == "processing", 0, err
}

// Record a new observation even if the subtitle text hasn't changed.
func ParseSubtitle(ctx context.Context, tx pgx.Tx, id int64) (bool, error) {
	var p apple.ProductPage
	var attempt int64
	err := tx.QueryRow(ctx, `SELECT track_id,country,locale,title,url,attempt_id FROM subtitle_requests
        WHERE id=$1 AND state='processing' FOR UPDATE`, id).Scan(&p.ID, &p.Country, &p.Locale, &p.Title, &p.Link, &attempt)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rec, err := archive.Load(ctx, tx, attempt)
	if err != nil {
		return false, err
	}
	sub, lang, ok := p.Subtitle(rec.Body)
	state := "invalid"
	if ok {
		_, err = tx.Exec(ctx, `INSERT INTO app_subtitles(request_id,attempt_id,observed_at,language,subtitle)
            VALUES ($1,$2,$3,$4,$5)`, id, attempt, rec.ReceivedAt, lang, sub)
		if err != nil {
			return false, err
		}
		state = "done"
	}
	_, err = tx.Exec(ctx, "UPDATE subtitle_requests SET state=$2 WHERE id=$1", id, state)
	return ok, err
}
