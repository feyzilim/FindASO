// Package ads collects Apple Ads search popularity. Only the caller of Fetch
// has the API token. Workers can parse saved responses but cannot contact Ads.
// The one stored credential is the web session in session.go, kept as
// ciphertext and used by SyncSession alone.
package ads

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

const Queue = "ads_parse"

type Service struct {
	pool       *pgxpool.Pool
	jobs       *river.Client[pgx.Tx]
	sessionKey []byte
}

type Fetcher interface {
	AdsPopularity(context.Context, int64, string, []byte) (apple.AdsResponse, error)
}

type Ticket struct {
	RunID  int64 `json:"ads_run_id"`
	Reused bool  `json:"reused"`
}

func Register(workers *river.Workers, pool *pgxpool.Pool) *Service {
	s := &Service{pool: pool}
	river.AddWorker(workers, &worker{s: s})
	river.AddWorker(workers, &keywordWorker{s: s})
	return s
}

func (s *Service) Bind(client *river.Client[pgx.Tx]) { s.jobs = client }

func requestKey(account int64, body []byte) [sha256.Size]byte {
	return sha256.Sum256(fmt.Appendf(nil, "%d\n%s", account, body))
}

// Pre-015 filtered requests used the original casing in their cache keys.
// Compare the migrated parameters and verify account ownership against the
// exact JSON bytes that were sent. Never reuse a page on query equality alone.
func legacyFilteredPage(ctx context.Context, tx pgx.Tx, account int64, q apple.PopularityQuery) (int64, error) {
	rows, err := tx.Query(ctx, `SELECT id,request_key,request_body::text FROM ads_runs
		WHERE query ? 'term' AND query=$1 AND state IN ('processing','done')
		AND created_at > clock_timestamp()-interval '24 hours'
		ORDER BY id DESC`, q)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var key, body []byte
		if err = rows.Scan(&id, &key, &body); err != nil {
			return 0, err
		}
		expected := requestKey(account, body)
		if bytes.Equal(expected[:], key) {
			return id, nil
		}
	}
	return 0, rows.Err()
}

// Fetch makes at most one physical call. Neither retries nor pagination may
// consume extra quota silently. PersistApple retries only the database commit.
func (s *Service) Fetch(ctx context.Context, client Fetcher, account int64, token string, q apple.PopularityQuery) (Ticket, error) {
	if err := apple.ValidateAdsAuth(account, token); err != nil {
		return Ticket{}, err
	}
	q, err := q.Resolve()
	if err != nil {
		return Ticket{}, err
	}
	body, err := q.Body()
	if err != nil {
		return Ticket{}, err
	}
	t, attempt, err := s.admit(ctx, false, requestKey(account, body), q, body, apple.AdsPopularityURL,
		func(tx pgx.Tx) (int64, error) {
			if q.Term == "" {
				return 0, nil
			}
			return legacyFilteredPage(ctx, tx, account, q)
		}, nil)
	if err != nil || t.Reused {
		return t, err
	}
	response, fetchErr := client.AdsPopularity(ctx, account, token, body)
	return t, s.persist(ctx, t.RunID, attempt, response, fetchErr, parseArgs{RunID: t.RunID})
}

// admit returns a recent successful run for the same request or reserves a
// new one. Reports and keyword requests use different Apple hosts and wait
// separately. A keyword run is one whose stored query has a "terms" list.
func (s *Service) admit(ctx context.Context, keywords bool, key [sha256.Size]byte, query any, body []byte, url string,
	legacy func(pgx.Tx) (int64, error), claim *sessionClaim) (Ticket, int64, error) {
	var t Ticket
	var attempt int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Serialize admission only, even for commands in different processes.
		// A bounded lease survives a killed process without holding a connection.
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(651239902)"); e != nil {
			return e
		}
		// An empty keyword answer is archived but cannot satisfy a retry.
		// Empty report pages, by contrast, mark the end of pagination.
		e := tx.QueryRow(ctx, `SELECT id FROM ads_runs WHERE request_key=$1 AND state IN ('processing','done')
			AND (NOT $2::boolean OR state='processing' OR row_count>0)
			AND created_at > clock_timestamp()-interval '24 hours' ORDER BY created_at DESC LIMIT 1`, key[:], keywords).Scan(&t.RunID)
		if e == nil {
			t.Reused = true
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if legacy != nil {
			t.RunID, e = legacy(tx)
			if e != nil {
				return e
			}
			if t.RunID != 0 {
				t.Reused = true
				return nil
			}
		}
		var wait int64
		if e = tx.QueryRow(ctx, `SELECT greatest(0,ceil(extract(epoch FROM max(resume_at)-clock_timestamp())))::bigint
			FROM ads_runs WHERE resume_at IS NOT NULL AND (query ? 'terms')=$1`, keywords).Scan(&wait); e != nil {
			return e
		}
		// The server may have started draining while waiting for admission.
		// BeginAds checks again after taking the remaining database locks.
		select {
		case <-archive.Draining(ctx):
			return archive.ErrDraining
		default:
		}
		if wait > 0 {
			return fmt.Errorf("Apple Ads busy or rate limited, retry in %d seconds", wait)
		}
		if path := os.Getenv("FINDASO_DISK_REPORT"); path != "" {
			if _, e = archive.FreeMiB(path); e != nil {
				return e
			}
		}
		// Order a stored-session grant against both deletion and replacement.
		// The lock ends with the attempt commit, before the HTTP call.
		if claim != nil {
			if e = claim.lock(ctx, tx); e != nil {
				return e
			}
		}
		if claim == nil {
			// Explicit commands and reports have no stored-session provenance.
			e = tx.QueryRow(ctx, `INSERT INTO ads_runs(request_key,query,request_body,resume_at)
				VALUES ($1,$2,$3,clock_timestamp()+interval '1 minute') RETURNING id`, key[:], query, body).Scan(&t.RunID)
		} else {
			// The queue scan and admission locks may have outlasted the
			// sampling window. Use the final target for both storage and settlement.
			e = tx.QueryRow(ctx, `INSERT INTO ads_runs(request_key,query,request_body,resume_at,
				session_saved_at,session_success_at,session_probe,measurement_minutes)
				VALUES ($1,$2,$3,clock_timestamp()+interval '1 minute',$4,$5,$6,
					CASE WHEN $7::smallint>0 AND clock_timestamp()<$5::timestamptz+make_interval(mins=>$7::int+2) THEN $7 END)
				RETURNING id,coalesce(measurement_minutes,0)`,
				key[:], query, body, claim.savedAt, claim.successAt, claim.probe, claim.target).Scan(&t.RunID, &claim.target)
		}
		if e != nil {
			return e
		}
		attempt, e = archive.BeginAds(ctx, tx, t.RunID, url)
		return e
	})
	if err != nil {
		return Ticket{}, 0, err
	}
	return t, attempt, nil
}

func (s *Service) persist(ctx context.Context, run, attempt int64, response apple.AdsResponse, fetchErr error, job river.JobArgs) error {
	_, err := archive.PersistApple(ctx, "ads", run, attempt, response.Response, fetchErr,
		func(saveCtx context.Context, rec archive.Response, _ bool, _ time.Duration) (time.Duration, error) {
			return 0, s.save(saveCtx, run, attempt, response, rec, job)
		})
	return err
}

func cooldown(r apple.AdsResponse) time.Duration {
	// An exhausted window rules out further requests even if Retry-After
	// for the individual rejection is shorter than its reset.
	exhausted := r.Remaining != nil && *r.Remaining == 0
	if exhausted && r.Reset != nil && *r.Reset > 0 {
		return max(r.RetryAfter, time.Duration(min(*r.Reset, 86400))*time.Second)
	}
	if r.RetryAfter > 0 {
		return r.RetryAfter
	}
	if r.Status == 429 || exhausted {
		if r.Reset != nil && *r.Reset > 0 {
			return time.Duration(min(*r.Reset, 86400)) * time.Second
		}
		return time.Minute
	}
	return 0
}

func (s *Service) save(ctx context.Context, run, attempt int64, r apple.AdsResponse, rec archive.Response, job river.JobArgs) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var state string
		if err := tx.QueryRow(ctx, "SELECT state FROM ads_runs WHERE id=$1 FOR UPDATE", run).Scan(&state); err != nil {
			return err
		}
		if state != "fetching" {
			return nil
		} // A prior COMMIT was acknowledged late.
		if err := archive.Save(ctx, tx, attempt, rec); err != nil {
			return err
		}
		state = "failed"
		if rec.Status == 200 && rec.ErrorMessage == "" {
			state = "processing"
			if _, err := s.jobs.InsertTx(ctx, tx, job, &river.InsertOpts{Queue: job.Kind()}); err != nil {
				return err
			}
		}
		var resume *time.Time
		if d := cooldown(r); d > 0 {
			until := rec.ReceivedAt.Add(d)
			resume = &until
		}
		_, err := tx.Exec(ctx, `UPDATE ads_runs SET state=$2,attempt_id=$3,rate_limit=$4,remaining=$5,
			reset_seconds=$6,resume_at=$7,error_message=$8 WHERE id=$1`,
			run, state, attempt, r.Limit, r.Remaining, r.Reset, resume, rec.ErrorMessage)
		return err
	})
}
