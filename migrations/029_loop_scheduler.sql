-- Only a job originally created by the global loop needs a marker.
-- An ordinary owner can subsequently join it without changing its identity.
CREATE TABLE loop_requests (
    search_id bigint UNIQUE REFERENCES search_runs,
    lookup_id bigint UNIQUE REFERENCES lookup_runs,
    subtitle_id bigint UNIQUE REFERENCES subtitle_requests,
    shared_at timestamptz,
    CHECK (num_nonnulls(search_id,lookup_id,subtitle_id)=1)
);

-- Keep the grant clock independent of the intake locks used by archival.
CREATE TABLE loop_turns (
    country text NOT NULL, locale text NOT NULL, last_slot bigint NOT NULL DEFAULT 0,
    PRIMARY KEY(country,locale),
    FOREIGN KEY(country,locale) REFERENCES loop_markets
);
INSERT INTO loop_turns(country,locale) SELECT country,locale FROM loop_markets;
CREATE VIEW loop_order AS
    SELECT country,locale,last_slot,max(last_slot) OVER (PARTITION BY country) AS country_slot
    FROM loop_turns;

-- Use the current job link so a repaired job inherits its original owner.
CREATE VIEW loop_fetch_jobs AS
    SELECT w.country,w.locale,r.job_id,r.retry_at,o.shared_at
    FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
    JOIN loop_requests o ON o.search_id=r.id
    JOIN river_job j ON j.id=r.job_id AND j.queue='fetch' AND j.kind='search_fetch'
        AND j.args->>'run_id'=r.id::text
    WHERE r.state='queued'
    UNION ALL
    SELECT r.country,r.locale,r.job_id,r.retry_at,o.shared_at
    FROM lookup_runs r JOIN loop_requests o ON o.lookup_id=r.id
    JOIN river_job j ON j.id=r.job_id AND j.queue='fetch' AND j.kind='lookup_fetch'
        AND j.args->>'run_id'=r.id::text
    WHERE r.state='queued'
    UNION ALL
    SELECT r.country,r.locale,r.job_id,r.retry_at,o.shared_at
    FROM subtitle_requests r JOIN loop_requests o ON o.subtitle_id=r.id
    JOIN river_job j ON j.id=r.job_id AND j.queue='fetch' AND j.kind='product_subtitle'
        AND j.args->>'request_id'=r.id::text
    WHERE r.state='queued';
CREATE VIEW loop_waiting AS
    SELECT country,locale,job_id,retry_at FROM loop_fetch_jobs WHERE shared_at IS NULL;
CREATE INDEX loop_ready_page ON loop_candidates(round_id,depth,id) WHERE state='ready';
