package search

import (
	"context"
	"sync"
	"time"
	"unicode/utf8"
	"weak"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
)

func loopWordKeys(locale string, fields ...string) []string {
	keys := []string{}
	seen := make(map[string]bool)
	for _, text := range fields {
		for _, line := range loopRuns(text, locale) {
			for _, word := range line {
				if utf8.RuneCountInString(word) > loopChars {
					continue
				}
				k := apple.KeywordKey(word)
				if k != "" && !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
	}
	return keys
}

type Progress struct {
	LoopStatus
	Stage    string `json:"stage"`
	Searched int64  `json:"searched"`
	Reused   int64  `json:"reused"`
	Zero     int64  `json:"zero"`
	Failed   int64  `json:"failed"`
}

// LoopMetrics is shared by the status command and the progress endpoint.
// A missing age means there is no known pending item, not a zero-second wait.
type LoopMetrics struct {
	NextRoundWords          *int64     `json:"next_round_words"`
	OldestWord              *time.Time `json:"oldest_word_at,omitempty"`
	OldestWordAgeSeconds    *int64     `json:"oldest_word_age_seconds"`
	OldestFirst10AgeSeconds *int64     `json:"oldest_first10_age_seconds"`
	CompletedSearches24h    int64      `json:"completed_searches_24h"`
	NewPageJobs24h          int64      `json:"new_page_jobs_24h"`
	NewPageJobsPerSearch24h *float64   `json:"new_page_jobs_per_search_24h"`
	UpdatedAt               time.Time  `json:"updated_at"`
}

// Read the switch, current round and pending intake from one snapshot.
// This deliberately never opens or advances a round.
func LoopProgress(ctx context.Context, p *pgxpool.Pool, country, locale string) (Progress, error) {
	var out Progress
	q, err := loopMarket(country, locale)
	if err != nil {
		return out, err
	}
	out.Country, out.Locale = q.Country, q.Locale
	out.Counts = map[string]int64{}
	err = pgx.BeginTxFunc(ctx, p, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := out.summary(ctx, tx); err != nil {
			return err
		}
		out.Stage = out.Phase
		if !out.Synced {
			out.Stage = "sync"
		}
		if !out.Enabled {
			out.Wait = "disabled"
		} else if !out.InScope {
			out.Wait = "outside_target"
		}
		if out.Round != 0 {
			err := tx.QueryRow(ctx, `WITH requested AS MATERIALIZED (
                SELECT d.run_id,coalesce(w.alias_of,w.id) AS watch_id
                FROM loop_dispatches d JOIN search_runs s ON s.id=d.run_id
                JOIN search_watches w ON w.id=s.watch_id
                JOIN loop_rounds b ON b.id=d.round_id
                WHERE d.round_id=$1 AND EXISTS(SELECT FROM http_attempts h WHERE h.run_id=d.run_id
                    AND h.started_at>=b.started_at AND (b.completed_at IS NULL OR h.started_at<=b.completed_at))
            )
            SELECT (SELECT count(DISTINCT watch_id) FROM requested),
                count(*) FILTER(WHERE c.state='reused' AND d.run_id IS NULL),
                count(*) FILTER(WHERE c.state='zero' OR (c.state='shared' AND r.state='done' AND r.result_count=0)),
                count(*) FILTER(WHERE c.state='failed' OR (c.state='shared' AND r.state IN ('invalid','failed')))
            FROM loop_candidates c LEFT JOIN requested d USING(run_id)
            LEFT JOIN search_runs r ON c.state='shared' AND r.id=c.run_id
            WHERE c.round_id=$1 AND c.depth>0`, out.Round).Scan(&out.Searched, &out.Reused, &out.Zero, &out.Failed)
			if err != nil {
				return err
			}
		}
		return out.readMetrics(ctx, p, tx)
	})
	return out, err
}

// Keep only the most recent count for each storefront in this process.
// A weak pool identity isolates databases without keeping a closed pool alive.
type pendingWords struct {
	pool             weak.Pointer[pgxpool.Pool]
	intake, revision int64
	count            pgtype.Int8
	oldest           pgtype.Timestamptz
}

var pendingWordCache sync.Map // [2]string{country, locale} -> *pendingWords

func (out *LoopStatus) readMetrics(ctx context.Context, p *pgxpool.Pool, tx pgx.Tx) error {
	out.LoopMetrics = &LoopMetrics{}
	words := pendingWords{pool: weak.Make(p)}
	var now time.Time
	var first10 *time.Time
	// All counters only increase. If any counter is missing, read directly.
	// Measure arrivals in one rolling window. Every valid Search can feed
	// discovery. Count only new loop-owned page requests, never the number
	// of applications in results, consumers, worker jobs or HTTP retries.
	err := tx.QueryRow(ctx, `SELECT intake,
        (SELECT CASE WHEN count(*)=3 THEN sum(revision)::bigint ELSE -1 END
         FROM loop_word_revisions WHERE country=$1 AND locale=$2),
        greatest((SELECT updated_at FROM loop_settings),
                 (SELECT updated_at FROM loop_rounds WHERE id=$3),
                 (SELECT max(ready_at) FROM loop_ready_sources WHERE country=$1 AND locale=$2),
                 (SELECT max(observed_at) FROM loop_search_inputs WHERE country=$1 AND locale=$2)),
        now(),
        (SELECT min(since) FROM loop_detail_tasks
         WHERE country=$1 AND locale=$2 AND priority AND phase<>'done'),
        (SELECT count(*) FROM loop_search_inputs WHERE country=$1 AND locale=$2 AND valid
         AND observed_at>now()-interval '24 hours' AND observed_at<=now()),
        (SELECT count(*) FROM subtitle_requests q JOIN loop_requests l ON l.subtitle_id=q.id
         WHERE q.country=$1 AND q.locale=$2 AND q.created_at>now()-interval '24 hours' AND q.created_at<=now())
        FROM loop_markets WHERE country=$1 AND locale=$2`, out.Country, out.Locale, out.Round).
		Scan(&words.intake, &words.revision, &out.UpdatedAt, &now, &first10, &out.CompletedSearches24h, &out.NewPageJobs24h)
	if err != nil {
		return err
	}
	if out.CompletedSearches24h > 0 {
		ratio := float64(out.NewPageJobs24h) / float64(out.CompletedSearches24h)
		out.NewPageJobsPerSearch24h = &ratio
	}
	if first10 != nil {
		age := max(0, int64(now.Sub(*first10)/time.Second))
		out.OldestFirst10AgeSeconds = &age
	}
	key := [2]string{out.Country, out.Locale}
	entry, _ := pendingWordCache.Load(key)
	prev, _ := entry.(*pendingWords)
	if prev != nil && prev.pool == words.pool && prev.intake == words.intake && prev.revision == words.revision {
		words = *prev
	} else {
		if err := tx.QueryRow(ctx, pendingWordsSQL, out.Country, out.Locale, words.intake).Scan(&words.count, &words.oldest); err != nil {
			return err
		}
		// A slow reader may finish after a newer snapshot has been cached.
		// Never hold a lock (or wait for another reader) while running SQL.
		if words.revision >= 0 {
			if prev == nil {
				pendingWordCache.LoadOrStore(key, &words)
			} else if prev.pool != words.pool || prev.intake <= words.intake && prev.revision <= words.revision {
				pendingWordCache.CompareAndSwap(key, prev, &words)
			}
		}
	}
	// Missing keys make both the count and the earliest time unknowable.
	// Return fresh values so callers cannot change an entry shared by readers.
	if words.count.Valid {
		n := words.count.Int64
		out.NextRoundWords = &n
		if words.oldest.Valid {
			at := words.oldest.Time
			out.OldestWord = &at
			// Only the timestamp is cached. Age advances on a cache hit too.
			age := max(0, int64(now.Sub(at)/time.Second))
			out.OldestWordAgeSeconds = &age
		}
	}
	return nil
}

const pendingWordsSQL = `WITH incoming AS MATERIALIZED (
            SELECT CASE WHEN s.word_refs=ARRAY[s.source_id,s.description_id,s.subtitle_id] THEN s.word_keys END AS word_keys,
                   s.word_since,s.ready_at
            FROM loop_ready_sources s WHERE s.country=$1 AND s.locale=$2 AND s.generation=$3
        ), words AS (
            SELECT k,min(coalesce(w.since_at,i.ready_at)) AS ready FROM incoming i
            CROSS JOIN LATERAL unnest(i.word_keys,i.word_since) w(k,since_at) WHERE k IS NOT NULL GROUP BY k
        )
        SELECT CASE WHEN NOT EXISTS(SELECT FROM incoming WHERE word_keys IS NULL) THEN count(*) END, min(ready)
        FROM words w WHERE NOT EXISTS(
            SELECT FROM loop_candidates c JOIN loop_rounds r ON r.id=c.round_id
            WHERE r.country=$1 AND r.locale=$2 AND c.depth=1 AND c.keyword_key=w.k
        ) AND NOT EXISTS(SELECT FROM loop_search_inputs s WHERE s.country=$1 AND s.locale=$2 AND s.keyword_key=w.k AND s.valid)`
