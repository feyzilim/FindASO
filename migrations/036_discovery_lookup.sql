-- A plan clears lookup_run_id after each pass. Preserve the outcome without
-- inferring a reason for historical plans or requiring writes from old clients.
ALTER TABLE app_discovery_plans ADD COLUMN lookup_status text
    CHECK (lookup_status IN ('pending','deferred','failed','cancelled','empty','missing_title','done'));

-- 033 could attach an already failed target between scheduler ticks. Only
-- release that link if both the receipt and the start of the target's one-hour
-- backoff predate even the earliest possible tick. While polling, 033
-- wrote next_at = tick + 5s. Do not re-open ambiguous failures inside
-- that window. Keep the original run and archive intact.
UPDATE app_discovery_plans p
SET lookup_run_id=NULL, lookup_status='deferred', next_at=t.next_at, missing_title=false
FROM lookup_targets t
JOIN lookup_runs r ON r.id=t.run_id AND r.country=t.country AND r.locale=t.locale
JOIN http_responses h ON h.attempt_id=r.attempt_id
WHERE p.mode<>'off' AND p.lookup_status IS NULL AND p.candidate_batches IS NULL
  AND (p.track_id,p.country,p.locale)=(t.track_id,t.country,t.locale)
  AND p.lookup_run_id=r.id AND r.state IN ('failed','invalid')
  AND greatest(h.received_at,t.next_at-interval '1 hour') < p.next_at-interval '5 seconds'
  AND p.next_at<t.next_at;
