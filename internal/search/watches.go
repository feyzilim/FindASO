// Package search owns keyword tracking, retrieval and rank history.
package search

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"findaso/internal/apple"
	"findaso/internal/jobs"
)

const MinInterval = 24 * time.Hour

// For legacy listings and automatic popularity, apply the same minimum as
// apple.HasMinKeywordLength before LIMIT. ICU alnum counts letters and decimal
// digits independently of the database's default locale.
const searchableWatchTerm = `normalize(w.term, NFC) COLLATE pg_catalog."und-x-icu" ~ '[[:alnum:]].*[[:alnum:]]'`

var ErrScheduleExists = errors.New("keyword already has a tracking schedule")

// Options control recurrence and optional detail collection.
// None of these change the identity of an Apple search.
type Options struct {
	KeepHidden bool // implicit refresh never restores a hidden listing
	Every      time.Duration
	Lookup     bool
	StartOnly  bool   // never replace an existing or paused schedule
	RequestID  string // optional idempotency key for one-off searches
}

type Ticket struct {
	Shared          bool      `json:"-"`
	RequestedLookup bool      `json:"requested_lookup"`
	AutoLookup      bool      `json:"auto_lookup"`
	WatchID         int64     `json:"watch_id"`
	RunID           int64     `json:"run_id"`
	Source          string    `json:"source"`
	ReuseUntil      time.Time `json:"reuse_until,omitzero"`
}

// Start serializes manual searches and schedules on one row per normalized
// keyword, storefront and ASC locale.
func (s *Service) Start(ctx context.Context, q apple.Query, opts Options) (Ticket, error) {
	// CLI and panel callers compare pending tickets by value.
	t, err := s.StartIn(ctx, s.pool, q, opts)
	t.Shared = false
	return t, err
}

func (s *Service) StartIn(ctx context.Context, db jobs.CommandDB, q apple.Query, opts Options) (Ticket, error) {
	every := opts.Every
	if opts.RequestID != "" && (every != 0 || !receiptID.MatchString(opts.RequestID)) {
		return Ticket{}, ErrReceiptID
	}
	if opts.Lookup && s.Catalog == nil {
		return Ticket{}, errors.New("lookup is not configured")
	}
	requested := q.Locale
	if requested == "" {
		requested = q.Language
	}
	q, err := q.Resolve()
	if err != nil {
		return Ticket{}, err
	}
	if every != 0 && (every < MinInterval || every > 365*24*time.Hour || every%time.Second != 0) {
		return Ticket{}, errors.New("tracking interval must be 24h to 8760h, in whole seconds")
	}
	key := apple.KeywordKey(q.Term)
	var t Ticket
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if opts.RequestID != "" {
			old, err := priorTicket(ctx, tx, q, opts)
			if err != nil || old.RunID != 0 {
				t = old
				return err
			}
		}
		createdID, err := insertWatch(ctx, tx, q, requested)
		if err != nil {
			return err
		}
		var id int64
		var now time.Time
		var scheduled bool
		if err = tx.QueryRow(ctx, `SELECT id,clock_timestamp(),interval_seconds>0 FROM search_watches
        WHERE keyword_key=$1 AND country=$2 AND locale=$3 AND alias_of IS NULL FOR UPDATE`, key, q.Country, q.Locale).Scan(&id, &now, &scheduled); err != nil {
			return err
		}
		// Check under the same lock as the write. Another tab may already
		// have configured a different interval or opted into Lookup.
		if opts.StartOnly && scheduled {
			return ErrScheduleExists
		}
		t, err = s.enqueue(ctx, tx, id, now, requested, q.Language, opts.Lookup, jobs.SearchPriority)
		// Only an explicit one-off search restores the listing, even on a cache hit.
		if err == nil && every == 0 && createdID == 0 && !opts.KeepHidden {
			_, err = tx.Exec(ctx, "UPDATE search_watches SET hidden_from_searches=false WHERE id=$1 AND hidden_from_searches", id)
		}
		if err == nil && opts.RequestID != "" {
			return recordReceipt(ctx, tx, opts.RequestID, q.Term, t)
		}
		if err != nil || every == 0 {
			return err
		}
		if !t.ReuseUntil.IsZero() && t.ReuseUntil.After(now.Add(every)) {
			return fmt.Errorf("Apple response valid until %s, select a longer interval", t.ReuseUntil.Format(time.RFC3339))
		}
		_, err = tx.Exec(ctx, `UPDATE search_watches SET active=true,
          next_at=CASE WHEN active AND interval_seconds=$2 THEN greatest(next_at,$4::timestamptz)
                   ELSE greatest(now()+make_interval(secs=>$2::int),$4::timestamptz) END,
          interval_seconds=$2,requested_locale=$3,auto_lookup=$5 WHERE id=$1`,
			id, int(every/time.Second), requested, t.ReuseUntil, opts.Lookup)
		return err
	})
	return t, err
}

// A zero ID means a manual request or a previous pass already owns the key.
func insertWatch(ctx context.Context, tx pgx.Tx, q apple.Query, requested string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO search_watches
        (term,country,language,result_limit,interval_seconds,active,keyword_key,locale,requested_locale)
        VALUES($1,$2,$3,$4,0,false,$5,$6,$7)
        ON CONFLICT DO NOTHING RETURNING id`,
		q.Term, q.Country, q.Language, apple.MaxResults, apple.KeywordKey(q.Term), q.Locale, requested).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// A legacy spelling such as ß can occupy the same folded key as
		// a valid request for ss. Pause the old schedule just as scheduleSearch
		// would. Only an explicit tracking request may activate it again.
		// Raw attempt URLs and individual request receipts are immutable.
		_, err = tx.Exec(ctx, `UPDATE search_watches w SET term=$4,active=false,next_at=NULL
			WHERE w.keyword_key=$1 AND w.country=$2 AND w.locale=$3 AND w.alias_of IS NULL
			  AND w.term<>$4 AND NOT (`+searchableWatchTerm+`)`,
			apple.KeywordKey(q.Term), q.Country, q.Locale, q.Term)
		return 0, err
	}
	return id, err
}

func (s *Service) Refresh(ctx context.Context, id int64) (Ticket, error) {
	var t Ticket
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var now time.Time
		var lang, requested, term string
		var lookup bool
		err := tx.QueryRow(ctx, `SELECT w.id,clock_timestamp(),l.search_lang,w.requested_locale,w.auto_lookup,w.term
            FROM search_watches old JOIN search_watches w ON w.id=coalesce(old.alias_of,old.id)
            JOIN apple_storefront_locales l ON l.country=w.country AND l.locale=w.locale
            WHERE old.id=$1 FOR UPDATE OF w`, id).Scan(&id, &now, &lang, &requested, &lookup, &term)
		if err != nil {
			return fmt.Errorf("watch unavailable for this storefront: %w", err)
		}
		if !apple.HasMinKeywordLength(term) {
			return apple.ErrShortKeyword
		}
		t, err = s.enqueue(ctx, tx, id, now, requested, lang, lookup, jobs.SearchPriority)
		return err
	})
	return t, err
}

func (s *Service) SetActive(ctx context.Context, id int64, active bool) error {
	return s.SetActiveIn(ctx, s.pool, id, active)
}

func (s *Service) SetActiveIn(ctx context.Context, db jobs.CommandDB, id int64, active bool) error {
	if active {
		var term string
		if err := db.QueryRow(ctx, "SELECT term FROM search_watches WHERE id=$1", id).Scan(&term); err != nil {
			return err
		}
		if !apple.HasMinKeywordLength(term) {
			return apple.ErrShortKeyword
		}
	}
	tag, err := db.Exec(ctx, `UPDATE search_watches SET active=$2,
        next_at=CASE WHEN $2 THEN COALESCE(next_at,now()) END
        WHERE id=$1 AND interval_seconds>=86400 AND alias_of IS NULL AND locale IS NOT NULL`, id, active)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("recurring watch %d not found or merged", id)
	}
	return nil
}

func (s *Service) enqueueDiscovery(ctx context.Context, tx pgx.Tx, id int64, at time.Time, requested, lang string) (Ticket, error) {
	return s.enqueue(ctx, tx, id, at, requested, lang, false, jobs.DiscoveryPriority)
}

// The watch must already be locked. One SQL snapshot covers both states so
// a parser committing concurrently cannot slip between cache and queue checks.
func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, id int64, at time.Time, requested, lang string, lookup bool, priority int) (Ticket, error) {
	ticket, err := s.enqueueSearch(ctx, tx, id, at, requested, lang, lookup, priority, false)
	if err != nil {
		return ticket, err
	}
	source := "manual"
	if priority == jobs.DiscoveryPriority {
		source = "app"
	}
	return ticket, markWatchSource(ctx, tx, id, source)
}

func markWatchSource(ctx context.Context, tx pgx.Tx, id int64, source string) error {
	_, err := tx.Exec(ctx, "INSERT INTO search_watch_sources(watch_id,source) VALUES($1,$2) ON CONFLICT DO NOTHING", id, source)
	return err
}

func (s *Service) enqueueSearch(ctx context.Context, tx pgx.Tx, id int64, at time.Time, requested, lang string, lookup bool, priority int, fromLoop bool) (Ticket, error) {
	t := Ticket{WatchID: id, Source: "queued", RequestedLookup: lookup, AutoLookup: lookup}
	var until *time.Time
	// A late replay may extend the wait for another request. While any
	// response blocks a new call, show the latest successful receipt.
	err := tx.QueryRow(ctx, `WITH cooldown AS MATERIALIZED (
        SELECT max(r.reuse_until) AS until_at
        FROM search_watches w JOIN search_runs r ON r.watch_id=w.id
        WHERE coalesce(w.alias_of,w.id)=$1 AND r.state='done' AND r.reuse_until>statement_timestamp()
    )
    SELECT r.id, r.auto_lookup,
        CASE WHEN r.state<>'done' THEN 'queued'
             WHEN h.fresh_until>clock_timestamp() THEN 'cache' ELSE 'archive' END,
        CASE WHEN r.state='done' THEN cooldown.until_at END
        FROM search_watches w JOIN search_runs r ON r.watch_id=w.id
        LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id
        CROSS JOIN cooldown
        WHERE coalesce(w.alias_of,w.id)=$1 AND
         (r.state IN ('queued','processing') OR (r.state='done' AND cooldown.until_at IS NOT NULL))
        ORDER BY (r.state='done') DESC,h.received_at DESC NULLS LAST,h.attempt_id DESC NULLS LAST,r.id DESC
        LIMIT 1 FOR UPDATE OF r`, id).Scan(&t.RunID, &t.AutoLookup, &t.Source, &until)
	if err == nil {
		t.Shared = until == nil
		if until != nil {
			t.ReuseUntil = until.UTC()
		} else if priority == jobs.SearchPriority {
			if err = jobs.PromoteSearch(ctx, tx, t.RunID); err != nil {
				return t, err
			}
		}
		if !fromLoop && priority != jobs.SearchPriority && until == nil {
			if err = jobs.SearchOwner.Share(ctx, tx, t.RunID); err != nil {
				return t, err
			}
		}
		if !lookup {
			return t, nil
		}
		t.AutoLookup = true
		// A shared in-flight measurement remembers every explicit opt-in.
		// An ordinary caller can never withdraw another request's choice.
		if _, err = tx.Exec(ctx, "UPDATE search_runs SET auto_lookup=true WHERE id=$1 AND NOT auto_lookup", t.RunID); err != nil {
			return t, err
		}
		if until != nil {
			// The search already completed. Use the stored results now, even
			// for --wait 0, and let the catalog coalesce fresh/pending IDs.
			_, err = s.processTx(ctx, tx, t.RunID, lookupSearch)
		}
		return t, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return t, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO search_runs(watch_id,scheduled_at,requested_locale,language,result_limit,auto_lookup)
        VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, id, at, requested, lang, apple.MaxResults, lookup).Scan(&t.RunID)
	if err != nil {
		return t, err
	}
	if fromLoop {
		if err = jobs.SearchOwner.MarkLoop(ctx, tx, t.RunID); err != nil {
			return t, err
		}
	}
	return t, s.linkJobAtPriority(ctx, tx, t.RunID, fetchArgs{RunID: t.RunID}, "fetch", priority)
}

func (s *Service) linkJob(ctx context.Context, tx pgx.Tx, runID int64, args river.JobArgs, queue string) error {
	return s.linkJobAtPriority(ctx, tx, runID, args, queue, jobs.SearchPriority)
}

func (s *Service) linkJobAtPriority(ctx context.Context, tx pgx.Tx, runID int64, args river.JobArgs, queue string, priority int) error {
	res, err := s.jobs.InsertTx(ctx, tx, args, &river.InsertOpts{Queue: queue, MaxAttempts: 8, Priority: priority})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE search_runs SET job_id=$2 WHERE id=$1", runID, res.Job.ID)
	return err
}

// Schedule reads the persistent calendar. Missed ticks lead to only one fresh
// measurement, whose actual observation time is the HTTP receive time.
func (s *Service) Schedule(ctx context.Context) error {
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return jobs.SyncLoop(ctx, tx) }); err != nil {
		return err
	}
	if err := s.repairSubtitles(ctx); err != nil {
		return err
	}
	if err := s.scheduleSearch(ctx); err != nil {
		return err
	}
	if s.Catalog != nil {
		if err := s.Catalog.Schedule(ctx); err != nil {
			return err
		}
		return s.scheduleDiscovery(ctx)
	}
	return nil
}

func (s *Service) scheduleSearch(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// A dropped/exhausted River job must not block this watch forever.
		if _, err := tx.Exec(ctx, `UPDATE search_runs r SET state='failed',error_message='worker stopped before completion'
       WHERE r.state IN ('queued','processing') AND NOT EXISTS (
       SELECT 1 FROM river_job j WHERE j.id=r.job_id AND j.state NOT IN ('cancelled','discarded','completed'))`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT w.id,w.next_at,w.requested_locale,l.search_lang,w.auto_lookup,w.term
      FROM search_watches w JOIN apple_storefront_locales l ON l.country=w.country AND l.locale=w.locale
      WHERE active AND alias_of IS NULL AND next_at<=now()
      ORDER BY next_at,w.id LIMIT 100 FOR UPDATE OF w SKIP LOCKED`)
		if err != nil {
			return err
		}
		type due struct {
			ID              int64
			At              time.Time
			Requested, Lang string
			Lookup          bool
			Term            string
		}
		targets, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
		if err != nil {
			return err
		}
		for _, t := range targets {
			if !apple.HasMinKeywordLength(t.Term) {
				// Pause legacy schedules without losing their settings or history.
				if _, err = tx.Exec(ctx, "UPDATE search_watches SET active=false,next_at=NULL WHERE id=$1", t.ID); err != nil {
					return err
				}
				continue
			}
			ticket, e := s.enqueue(ctx, tx, t.ID, t.At, t.Requested, t.Lang, t.Lookup, jobs.SearchPriority)
			if e != nil {
				return e
			}
			if !ticket.ReuseUntil.IsZero() {
				_, err = tx.Exec(ctx, "UPDATE search_watches SET next_at=$2 WHERE id=$1", t.ID, ticket.ReuseUntil)
				if err != nil {
					return err
				}
				continue
			}
			if _, err = tx.Exec(ctx, `UPDATE search_watches SET next_at=now()+make_interval(secs=>interval_seconds) WHERE id=$1`, t.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// Wait follows a submitted run without holding a PostgreSQL connection.
func (s *Service) Wait(ctx context.Context, runID int64) (string, error) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		var state string
		if err := s.pool.QueryRow(ctx, "SELECT state FROM search_runs WHERE id=$1", runID).Scan(&state); err != nil {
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
