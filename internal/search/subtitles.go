package search

import (
	"context"
	"errors"
	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"time"
)

type productFetcher interface {
	Product(context.Context, apple.ProductPage) (apple.Response, error)
}
type subtitleArgs struct {
	ID    int64 `json:"request_id"`
	Parse bool  `json:"parse"`
}

func (subtitleArgs) Kind() string { return "product_subtitle" }

type subtitleWorker struct {
	river.WorkerDefaults[subtitleArgs]
	s *Service
}

func (w *subtitleWorker) Work(ctx context.Context, j *river.Job[subtitleArgs]) error {
	if j.Args.Parse {
		return w.s.parseSubtitle(ctx, j.Args.ID)
	}
	return archive.WorkFetch(ctx, j.Args.ID, w.s.fetchSubtitle)
}
func (s *Service) subtitleJob(ctx context.Context, tx pgx.Tx, id int64, parse bool) error {
	queue := "fetch"
	if parse {
		queue = "parse"
	}
	res, err := s.jobs.InsertTx(ctx, tx, subtitleArgs{id, parse}, &river.InsertOpts{Queue: queue, Priority: 4, MaxAttempts: 8})
	if err != nil {
		return err
	}
	return catalog.LinkSubtitleJob(ctx, tx, id, res.Job.ID)
}

var ErrSubtitleWindow = errors.New("subtitles require a successful search within 24 hours")

func (s *Service) Subtitles(ctx context.Context, run int64) (map[string]int, error) {
	return s.SubtitlesIn(ctx, s.pool, run, "")
}

func (s *Service) SubtitlesIn(ctx context.Context, db jobs.CommandDB, run int64, operation string) (map[string]int, error) {
	if _, ok := s.apple.(productFetcher); !ok {
		return nil, errors.New("product pages unavailable")
	}
	counts := map[string]int{"queued": 0, "shared": 0}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		m, err := readMeasurement(ctx, tx, run)
		if err != nil {
			return err
		}
		if time.Since(m.at) > 24*time.Hour {
			return ErrSubtitleWindow
		}
		var variants []string
		err = tx.QueryRow(ctx, "SELECT evidence->'variants' FROM search_difficulty WHERE run_id=$1 AND formula=$2 ORDER BY id DESC LIMIT 1", run, formula).Scan(&variants)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		q := words(m.term, m.locale)
		seen := map[int64]bool{}
		for _, a := range m.rivals {
			if q == "" || a.Position > 10 || seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			a.measure(q, m.locale, variants)
			if !a.CanFetch {
				continue
			}
			id, created, err := catalog.RequestSubtitle(ctx, tx, a.page, a.version)
			if err != nil {
				return err
			}
			if created {
				if err = s.subtitleJob(ctx, tx, id, false); err != nil {
					return err
				}
				counts["queued"]++
			} else {
				counts["shared"]++
			}
			if operation != "" {
				src := "shared"
				if created {
					src = "queued"
				}
				if err = jobs.Link(ctx, tx, operation, "subtitles", id, a.ID, src); err != nil {
					return err
				}
			}
			if _, err = tx.Exec(ctx, "INSERT INTO search_subtitles VALUES($1,$2) ON CONFLICT DO NOTHING", run, id); err != nil {
				return err
			}
		}
		// A cache hit may have completed just before this association.
		return rescoreSubtitles(ctx, tx, run, 0)
	})
	return counts, err
}

func (s *Service) fetchSubtitle(ctx context.Context, id int64) (time.Duration, error) {
	client, ok := s.apple.(productFetcher)
	if !ok {
		return 0, errors.New("product pages unavailable")
	}
	var req catalog.PageAttempt
	var wait time.Duration
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		wait, err = req.Begin(ctx, tx, id)
		return err
	})
	if err != nil || req.Attempt == 0 {
		return wait, err
	}
	response, fetchErr := client.Product(ctx, req.Page)
	return archive.PersistApple(ctx, "subtitle", id, req.Attempt, response, fetchErr,
		func(ctx context.Context, rec archive.Response, transient bool, delay time.Duration) (time.Duration, error) {
			err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
				var parse bool
				var err error
				parse, wait, err = req.Save(ctx, tx, id, rec, transient, delay)
				if err != nil || !parse {
					return err
				}
				return s.subtitleJob(ctx, tx, id, true)
			})
			return wait, err
		})
}

func (s *Service) parseSubtitle(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ok, err := catalog.ParseSubtitle(ctx, tx, id)
		if err != nil || !ok {
			return err
		}
		return rescoreSubtitles(ctx, tx, 0, id)
	})
}

// Lock even an existing pending marker until the new observations/links
// commit. Otherwise a concurrent scorer could consume it with an old snapshot.
func rescoreSubtitles(ctx context.Context, tx pgx.Tx, run, request int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO difficulty_pending(run_id)
        SELECT DISTINCT l.run_id FROM search_subtitles l JOIN app_subtitles a USING(request_id)
        WHERE l.run_id=$1 OR l.request_id=$2 ORDER BY l.run_id
        ON CONFLICT (run_id) DO UPDATE SET due_at=least(difficulty_pending.due_at,excluded.due_at)`, run, request)
	return err
}

// Restore an interrupted job from its durable phase, never refetch archived HTML.
func (s *Service) repairSubtitles(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,state='processing' FROM subtitle_requests q
            WHERE state IN ('queued','processing') AND NOT EXISTS (
            SELECT FROM river_job j WHERE j.id=q.job_id AND j.state NOT IN ('cancelled','discarded','completed'))
            ORDER BY id LIMIT 20 FOR UPDATE SKIP LOCKED`)
		if err != nil {
			return err
		}
		args, err := pgx.CollectRows(rows, pgx.RowToStructByPos[subtitleArgs])
		if err != nil {
			return err
		}
		for _, a := range args {
			if err = s.subtitleJob(ctx, tx, a.ID, a.Parse); err != nil {
				return err
			}
		}
		return nil
	})
}
