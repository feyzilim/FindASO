package ads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
)

type parseArgs struct {
	RunID int64 `json:"ads_run_id"`
}

func (parseArgs) Kind() string { return Queue }

type worker struct {
	river.WorkerDefaults[parseArgs]
	s *Service
}

func (w *worker) Work(ctx context.Context, j *river.Job[parseArgs]) error {
	return w.s.process(ctx, j.Args.RunID, false)
}

// Process can finish or verify an archived page without authentication.
// Serialize with the recovery job, including if the CLI died after the save.
func (s *Service) Process(ctx context.Context, id int64) error {
	return s.process(ctx, id, true)
}

func (s *Service) process(ctx context.Context, id int64, replay bool) error {
	return s.processIn(ctx, s.pool, id, replay)
}

func (s *Service) processIn(ctx context.Context, db jobs.CommandDB, id int64, replay bool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var state string
		var keywords bool
		var query []byte
		var attempt *int64
		var count, total *int
		err := tx.QueryRow(ctx, `SELECT state,query ? 'terms',query::text,attempt_id,row_count,total_count FROM ads_runs WHERE id=$1 FOR UPDATE`, id).
			Scan(&state, &keywords, &query, &attempt, &count, &total)
		if err != nil {
			return err
		}
		if state != "processing" && !replay {
			return nil
		}
		if attempt == nil || state == "failed" {
			return fmt.Errorf("ads run %d has no complete HTTP 200 response", id)
		}
		r, err := archive.Load(ctx, tx, *attempt)
		if err != nil {
			return err
		}
		if r.Status != 200 || r.ErrorMessage != "" {
			return errors.New("cannot process incomplete Ads response")
		}
		if keywords {
			return processKeywords(ctx, tx, id, state, count, query, r)
		}
		var q apple.PopularityQuery
		if err = json.Unmarshal(query, &q); err != nil {
			return err
		}
		// A legacy filter can fit the original wire limit but grow when
		// lowercased. Verify its original spelling against the saved filter.
		if len(q.Term) > 1024 {
			var original string
			err = tx.QueryRow(ctx, `SELECT f->>'value' FROM ads_runs r,
				json_array_elements(r.request_body->'filters') f
				WHERE r.id=$1 AND f->>'field'='searchTerm'`, id).Scan(&original)
			if err != nil || apple.AdsKeyword(original, q.Country) != q.Term {
				return errors.New("archived Ads filter does not match request")
			}
			q.Term = original
		}
		page, err := apple.ParsePopularity(r.Body, q)
		if state == "done" {
			if err != nil || count == nil || len(page.Rows) != *count || !reflect.DeepEqual(total, page.TotalCount) {
				return errors.New("archived Ads report no longer matches saved count")
			}
			rows, err := tx.Query(ctx, `SELECT country,month,genre,term,rank_in_genre,genre_score,score,tier
				FROM ads_popularity WHERE run_id=$1 ORDER BY row_number`, id)
			if err != nil {
				return err
			}
			saved, err := pgx.CollectRows(rows, pgx.RowToStructByPos[apple.PopularityRow])
			if err != nil {
				return err
			}
			// Also accept rows written by an older worker during rollback.
			for i := range saved {
				saved[i].Term = apple.AdsKeyword(saved[i].Term, saved[i].Country)
			}
			if !reflect.DeepEqual(saved, page.Rows) {
				return errors.New("archived Ads report no longer matches saved rows")
			}
			return nil
		}
		if err != nil {
			_, err = tx.Exec(ctx, `UPDATE ads_runs SET state='invalid',error_message=$2 WHERE id=$1`, id, err.Error())
			return err
		}
		if len(page.Rows) > 0 {
			_, err = tx.CopyFrom(ctx, pgx.Identifier{"ads_popularity"},
				[]string{"run_id", "row_number", "country", "month", "genre", "term", "keyword_key", "rank_in_genre", "genre_score", "score", "tier"},
				pgx.CopyFromSlice(len(page.Rows), func(i int) ([]any, error) {
					v := page.Rows[i]
					return []any{id, i + 1, v.Country, v.Month, v.Genre, v.Term, apple.KeywordKey(v.Term), v.Rank, v.GenreScore, v.Score, v.Tier}, nil
				}))
			if err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE ads_runs SET state='done',row_count=$2,total_count=$3,error_message='' WHERE id=$1`, id, len(page.Rows), page.TotalCount)
		return err
	})
}

func (s *Service) ReplayIn(ctx context.Context, tx pgx.Tx, id int64) error {
	return s.processIn(ctx, tx, id, true)
}
