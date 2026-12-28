package search

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/jobs"
)

const discoveryBatchSize = 10

// The threshold is global, not per plan. Serialize admission only for
// automatic discovery. Manual and scheduled fetches never take this lock.
func discoveryRoom(ctx context.Context, tx pgx.Tx) (bool, error) {
	var locked, room bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(651239902)").Scan(&locked); err != nil || !locked {
		return false, err
	}
	err := tx.QueryRow(ctx, `SELECT count(*) < $1 FROM (
    SELECT job_id FROM search_runs WHERE state='queued'
    UNION ALL
    SELECT job_id FROM lookup_runs WHERE state='queued'
 ) pending JOIN river_job j ON j.id=pending.job_id
 WHERE j.queue='fetch' AND j.priority=$2
 AND NOT EXISTS (SELECT FROM loop_waiting w WHERE w.job_id=j.id)`, discoveryBatchSize, jobs.DiscoveryPriority).Scan(&room)
	return room, err
}

// A tick releases one group for the oldest eligible plan. Advance its
// cursor atomically with the Search links and River jobs. This also rotates
// other due storefronts to the front while a large scan is in progress.
func (s *Service) scheduleDiscovery(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var d Discovery
		var requested, operation string
		var ai bool
		var lookupID *int64
		var raw []byte
		var candidateCount, processed, count int
		err := tx.QueryRow(ctx, `SELECT p.track_id,p.country,p.locale,coalesce(p.keyword_limit,p.batch_size),
        p.lookup_run_id,p.requested_locale,p.candidate_batches->p.batch_cursor,
        p.candidate_count,p.processed_count,p.current_search_count,p.use_ai,coalesce(p.mcp_operation::text,'')
        FROM app_discovery_plans p JOIN tracked_apps t ON t.track_id=p.track_id AND t.active
        WHERE p.next_at<=now() ORDER BY p.next_at,p.track_id,p.country,p.locale LIMIT 1
        FOR SHARE OF t SKIP LOCKED FOR UPDATE OF p SKIP LOCKED`).
			Scan(&d.TrackID, &d.Country, &d.Locale, &d.Limit, &lookupID, &requested, &raw, &candidateCount, &processed, &count, &ai, &operation)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		ok, err := discoveryRoom(ctx, tx)
		if err != nil || !ok {
			return err
		}
		if lookupID == nil {
			// Commit the Lookup separately, before acquiring Search locks.
			tickets, e := s.Catalog.DiscoveryLookup(ctx, tx, d.Country, d.Locale, requested, d.TrackID)
			if e != nil {
				return e
			}
			t := tickets[0]
			if t.Shared {
				t.Source = "shared"
			}
			if t.Source == "backoff" {
				// This failed run belongs to an earlier request. Re-acquire
				// the target at its deadline, sharing any intervening retry.
				_, e = tx.Exec(ctx, `UPDATE app_discovery_plans SET lookup_status='deferred',next_at=$4,missing_title=false,
					progress_reason='lookup_deferred',ai_notice=CASE WHEN progress_reason IN ('scheduled','lookup_deferred') THEN ai_notice END
					WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale, t.NextAt)
				return e
			}
			if operation != "" {
				if e = jobs.Link(ctx, tx, operation, "lookup", t.RunID, d.TrackID, t.Source); e != nil {
					return e
				}
			}
			_, e = tx.Exec(ctx, `UPDATE app_discovery_plans SET lookup_run_id=$4,lookup_status='pending',
				progress_reason='lookup_pending',ai_notice=CASE WHEN progress_reason IN ('scheduled','lookup_deferred') THEN ai_notice END,
				next_at=clock_timestamp(),missing_title=false
				WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale, t.RunID)
			return e
		}
		var group []candidate
		if candidateCount == 0 {
			var status string
			var retryAt *time.Time
			err = tx.QueryRow(ctx, `SELECT CASE
				WHEN r.state='queued' AND r.error_message<>'' AND r.retry_at>now() THEN 'deferred'
				WHEN r.state IN ('queued','processing') THEN 'pending'
				WHEN r.state='invalid' OR (r.state='done' AND o.track_id IS NULL) THEN 'failed'
				WHEN r.state='done' AND o.version_id IS NULL THEN 'empty'
				ELSE r.state END,r.retry_at
				FROM lookup_runs r LEFT JOIN app_observations o ON o.attempt_id=r.attempt_id AND o.track_id=$2
				WHERE r.id=$1`, *lookupID, d.TrackID).Scan(&status, &retryAt)
			if err != nil {
				return err
			}
			switch status {
			case "pending", "deferred":
				_, err = tx.Exec(ctx, `UPDATE app_discovery_plans SET lookup_status=$4,progress_reason='lookup_'||$4,
					next_at=CASE WHEN $4='deferred' THEN $5 ELSE clock_timestamp()+interval '5 seconds' END
					WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale, status, retryAt)
				return err
			case "empty", "failed", "cancelled":
				return d.finishDiscovery(ctx, tx, 0, status)
			}
			p, e := s.preview(ctx, tx, d, lookupID, ai, false)
			if e != nil {
				return e
			}
			if p.MissingTitle {
				return d.finishDiscovery(ctx, tx, 0, "missing_title")
			}
			if operation != "" && p.AI != nil && p.AI.RunID != 0 {
				if err = jobs.Link(ctx, tx, operation, "ai", p.AI.RunID, d.TrackID, "plan"); err != nil {
					return err
				}
			}
			if p.AI.waiting() {
				_, err = tx.Exec(ctx, `UPDATE app_discovery_plans SET lookup_status='done',progress_reason='ai_pending',
					next_at=clock_timestamp()+interval '5 seconds' WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale)
				return err
			}
			if p.AI != nil && (p.AI.State == "failed" || p.AI.State == "disabled") {
				_, err = tx.Exec(ctx, `UPDATE app_discovery_plans SET ai_notice=CASE
					WHEN ai_notice IN ('settings_changed','settings_changed_fallback') THEN 'settings_changed_fallback'
					ELSE 'fallback' END WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale)
				if err != nil {
					return err
				}
			}
			group, candidateCount = p.Candidates, len(p.Candidates)
			if candidateCount > discoveryBatchSize {
				// Freeze the ranked selection once. A new Ads import, a restart
				// or a different plan must not change the remaining candidates.
				batches := slices.Collect(slices.Chunk(group, discoveryBatchSize))
				snapshot, e := json.Marshal(batches)
				if e != nil {
					return e
				}
				_, e = tx.Exec(ctx, `UPDATE app_discovery_plans SET lookup_status='done',progress_reason='planning',candidate_batches=$4,candidate_count=$5
               WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale, snapshot, candidateCount)
				if e != nil {
					return e
				}
				group = batches[0]
			}
		} else if err = json.Unmarshal(raw, &group); err != nil {
			return err
		}

		// Consistent lock ordering, independently of ranking within a group.
		slices.SortFunc(group, func(a, b candidate) int {
			return strings.Compare(apple.KeywordKey(a.Term), apple.KeywordKey(b.Term))
		})
		for _, c := range group {
			added, e := s.addDiscoveryFor(ctx, tx, d, c, requested, operation)
			if e != nil {
				return e
			}
			if added {
				count++
			}
		}
		processed += len(group)
		if processed < candidateCount {
			_, err = tx.Exec(ctx, `UPDATE app_discovery_plans SET batch_cursor=batch_cursor+1,processed_count=$4,
           current_search_count=$5,next_at=clock_timestamp(),progress_reason='planning'
           WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale, processed, count)
			return err
		}
		return d.finishDiscovery(ctx, tx, count, "done")
	})
}

func (d Discovery) finishDiscovery(ctx context.Context, tx pgx.Tx, count int, status string) error {
	_, err := tx.Exec(ctx, `UPDATE app_discovery_plans SET lookup_run_id=NULL,
        last_planned_at=clock_timestamp(),last_search_count=$4,lookup_status=$5,missing_title=($5='missing_title'),
        progress_reason=CASE WHEN $5='missing_title' THEN 'missing_title' WHEN $5<>'done' THEN 'lookup_'||$5
                             WHEN $4=0 THEN 'no_candidates' ELSE 'planned' END,
        mode=CASE WHEN mode='daily' THEN mode ELSE 'off' END,
        next_at=CASE WHEN mode='daily' THEN clock_timestamp()+interval '24 hours' END
        WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale, count, status)
	return err
}
