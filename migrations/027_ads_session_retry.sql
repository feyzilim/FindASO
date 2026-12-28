-- Only shorten the former six-hour failure delay. A healthy idle check,
-- an expired or newly saved session and an in-flight claim keep their times.
UPDATE ads_session s
SET next_at = greatest(s.next_at - interval '5 hours 55 minutes',
    (SELECT max(resume_at) FROM ads_runs WHERE resume_at IS NOT NULL AND query ? 'terms'))
FROM ads_runs a JOIN http_responses h ON h.attempt_id = a.attempt_id
WHERE s.id = 1 AND s.state = 'active' AND s.last_error <> ''
    AND s.last_run_id = a.id AND a.query ? 'terms' AND s.saved_at <= a.created_at
    AND s.next_at > now()
    AND s.next_at BETWEEN h.received_at + interval '6 hours'
                      AND h.received_at + interval '6 hours 2 minutes';
