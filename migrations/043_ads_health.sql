-- Cookie-free attribution. Only a newly admitted saved-session call gets
-- these fields. Legacy requests and manual CLI calls have unknown provenance.
ALTER TABLE ads_runs
    ADD COLUMN session_saved_at timestamptz,
    ADD COLUMN session_success_at timestamptz,
    ADD COLUMN session_probe boolean,
    ADD COLUMN measurement_minutes smallint CHECK (measurement_minutes IN (10,15,20,30,60));
CREATE INDEX ads_session_history ON ads_runs (session_saved_at, id DESC)
    WHERE session_saved_at IS NOT NULL;
CREATE INDEX ads_session_measurements ON ads_runs (session_saved_at, id DESC)
    WHERE measurement_minutes IS NOT NULL;

-- The experiment is opt-in. Its start stamp also guards against a late
-- response advancing a stopped or restarted experiment.
ALTER TABLE ads_session
    -- If a 042 worker records a later outcome during rollback, its
    -- last_run_id no longer matches these counters.
    ADD COLUMN health_run_id bigint,
    ADD COLUMN failures integer NOT NULL DEFAULT 0 CHECK (failures>=0),
    ADD COLUMN html_503s integer NOT NULL DEFAULT 0 CHECK (html_503s>=0),
    ADD COLUMN measurement_started_at timestamptz,
    ADD COLUMN measurement_minutes smallint NOT NULL DEFAULT 0
        CHECK (measurement_minutes IN (0,10,15,20,30,60));

-- Only last_run_id is known to have used the current stored session.
-- Don't infer the origin of old requests from their timestamps.
UPDATE ads_session s SET failures=1, health_run_id=s.last_run_id,
    html_503s=CASE WHEN last_error='http_503' AND h.status=503 AND lower(split_part(h.content_type,';',1))='text/html' THEN 1 ELSE 0 END
FROM ads_runs r JOIN http_responses h ON h.attempt_id=r.attempt_id
WHERE s.last_run_id=r.id AND s.last_error NOT IN ('','busy','unreadable') AND r.created_at>=s.saved_at;
