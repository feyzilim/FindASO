package catalog

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
)

type Fetcher interface {
	Lookup(context.Context, apple.LookupQuery) (apple.Response, error)
}
type Service struct {
	pool  *pgxpool.Pool
	apple Fetcher
	jobs  *river.Client[pgx.Tx]
}
type fetchArgs struct {
	RunID int64 `json:"run_id"`
}

func (fetchArgs) Kind() string { return "lookup_fetch" }

type parseArgs struct {
	RunID int64 `json:"run_id"`
}

func (parseArgs) Kind() string { return "lookup_parse" }

type fetchWorker struct {
	river.WorkerDefaults[fetchArgs]
	s *Service
}
type parseWorker struct {
	river.WorkerDefaults[parseArgs]
	s *Service
}

func (w *fetchWorker) Work(ctx context.Context, j *river.Job[fetchArgs]) error {
	return archive.WorkFetch(ctx, j.Args.RunID, w.s.fetch)
}
func (w *parseWorker) Work(ctx context.Context, j *river.Job[parseArgs]) error {
	err := w.s.Process(ctx, j.Args.RunID)
	// A delayed delivery must not turn cancellation into another River retry.
	if err == errLookupCancelled {
		return nil
	}
	return err
}

// Register uses the same River workers, queues and database as Search.
func Register(workers *river.Workers, pool *pgxpool.Pool, client Fetcher) *Service {
	s := &Service{pool: pool, apple: client}
	river.AddWorker(workers, &fetchWorker{s: s})
	river.AddWorker(workers, &parseWorker{s: s})
	return s
}
func (s *Service) Bind(client *river.Client[pgx.Tx]) { s.jobs = client }

func (s *Service) linkJob(ctx context.Context, tx pgx.Tx, id int64, parse bool) error {
	return s.linkJobAtPriority(ctx, tx, id, parse, jobs.LookupPriority)
}

func (s *Service) linkJobAtPriority(ctx context.Context, tx pgx.Tx, id int64, parse bool, priority int) error {
	var args river.JobArgs = fetchArgs{RunID: id}
	opts := &river.InsertOpts{Queue: "fetch", MaxAttempts: 8, Priority: priority}
	if parse {
		args = parseArgs{RunID: id}
		opts.Queue = "parse"
		opts.Priority = 1
	}
	res, err := s.jobs.InsertTx(ctx, tx, args, opts)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE lookup_runs SET job_id=$2 WHERE id=$1", id, res.Job.ID)
	return err
}

// Schedule recovers lost jobs and collects due applications per storefront.
// Recheck the calendar and pause flag under lock in enqueue.
func (s *Service) Schedule(ctx context.Context) error {
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT r.id,r.state,coalesce(j.state::text,'missing'),
          r.state='queued' AND (cardinality(r.ids)=1 OR EXISTS(SELECT FROM loop_requests o WHERE o.lookup_id=r.id AND o.shared_at IS NULL)) AND EXISTS(
              SELECT FROM lookup_targets t WHERE t.run_id=r.id AND t.discovery_only AND NOT t.active)
          FROM lookup_runs r LEFT JOIN river_job j ON j.id=r.job_id
          WHERE r.state IN ('queued','processing') AND (j.id IS NULL OR j.state IN ('cancelled','discarded','completed'))
          ORDER BY r.id LIMIT 50 FOR UPDATE OF r SKIP LOCKED`)
		if err != nil {
			return err
		}
		type orphan struct {
			ID         int64
			State, Job string
			Discovery  bool
		}
		lost, err := pgx.CollectRows(rows, pgx.RowToStructByPos[orphan])
		if err != nil {
			return err
		}
		for _, r := range lost {
			if r.Job == "discarded" || r.Job == "cancelled" {
				err = s.finish(ctx, tx, r.ID, "failed", "worker stopped before completion", nil, nil)
			} else if r.Discovery {
				// Serialize with promotions. Revisit a locked or changed
				// target on the next tick, without reversing lock order.
				var owned bool
				if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM lookup_targets
					WHERE run_id=$1 AND discovery_only AND NOT active FOR UPDATE SKIP LOCKED)`, r.ID).Scan(&owned); err != nil {
					return err
				}
				if !owned {
					continue
				}
				err = s.linkJobAtPriority(ctx, tx, r.ID, false, jobs.DiscoveryPriority)
			} else {
				err = s.linkJob(ctx, tx, r.ID, r.State == "processing")
			}
			if err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	rows, err := s.pool.Query(ctx, `SELECT country,locale,requested_locale,array_agg(track_id ORDER BY track_id)
        FROM (SELECT track_id,country,locale,requested_locale FROM lookup_targets
              WHERE active AND next_at<=statement_timestamp() ORDER BY next_at LIMIT 200) due
        GROUP BY country,locale,requested_locale ORDER BY min(track_id)`)
	if err != nil {
		return err
	}
	type group struct {
		Country, Locale, Requested string
		IDs                        []int64
	}
	groups, err := pgx.CollectRows(rows, pgx.RowToStructByPos[group])
	if err != nil {
		return err
	}
	for _, g := range groups {
		err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			_, err := s.enqueue(ctx, tx, apple.LookupQuery{IDs: g.IDs, Country: g.Country, Locale: g.Locale, Language: apple.SearchLang(g.Locale)}, g.Requested, false, true, jobs.LookupPriority)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Wait(ctx context.Context, runID int64) (string, error) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		var state string
		if err := s.pool.QueryRow(ctx, "SELECT state FROM lookup_runs WHERE id=$1", runID).Scan(&state); err != nil {
			return "", err
		}
		if state != "queued" && state != "processing" {
			return state, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
		}
	}
}
