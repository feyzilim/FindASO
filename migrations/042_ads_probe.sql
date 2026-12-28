-- The session lease and retry deadline stay in next_at. A successful idle
-- check must only postpone the next probe, never newly requested keywords.
ALTER TABLE ads_session ADD COLUMN probe_at timestamptz;

-- A healthy legacy session slept for six hours. A running claim lasts at
-- most ten minutes. Leave errors, provider waits and live claims alone.
UPDATE ads_session SET probe_at=next_at,
    next_at=greatest(now(),checked_at+interval '1 minute',
        (SELECT max(resume_at) FROM ads_runs WHERE query ? 'terms' AND resume_at IS NOT NULL))
WHERE state='active' AND last_error='' AND next_at>clock_timestamp()+interval '10 minutes';

-- Only partial replies need the original requested spellings. Full replies
-- are already indexed by country and keyword in ads_keyword_popularity.
CREATE INDEX ads_partial_keywords ON ads_runs ((query->>'country'),attempt_id)
    WHERE state='done' AND query ? 'terms' AND row_count>0
      AND row_count<jsonb_array_length(query->'terms');
