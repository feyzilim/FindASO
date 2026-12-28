CREATE TABLE search_watches (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    term text NOT NULL CHECK (length(term) > 0),
    country text NOT NULL CHECK (length(country) = 2),
    language text NOT NULL CHECK (language IN ('', 'en_us', 'ja_jp')),
    result_limit integer NOT NULL CHECK (result_limit BETWEEN 1 AND 200),
    interval_seconds integer NOT NULL CHECK (interval_seconds = 0 OR interval_seconds >= 60),
    active boolean NOT NULL,
    next_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (term, country, language, result_limit),
    CHECK (active = (next_at IS NOT NULL) AND (NOT active OR interval_seconds > 0))
);
CREATE INDEX search_due ON search_watches(next_at) WHERE active;

CREATE TABLE search_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    watch_id bigint NOT NULL REFERENCES search_watches,
    scheduled_at timestamptz NOT NULL,
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','processing','done','invalid','failed')),
    attempt_id bigint UNIQUE REFERENCES http_responses,
    result_count integer CHECK (result_count BETWEEN 0 AND 200),
    error_message text NOT NULL DEFAULT '',
    UNIQUE (watch_id, scheduled_at),
    CHECK ((state = 'done') = (result_count IS NOT NULL)),
    CHECK (state IN ('queued','failed') OR attempt_id IS NOT NULL)
);
CREATE UNIQUE INDEX search_active ON search_runs(watch_id) WHERE state IN ('queued','processing');
CREATE INDEX search_pending ON search_runs(scheduled_at) WHERE state IN ('queued','processing');
ALTER TABLE http_attempts ADD FOREIGN KEY (run_id) REFERENCES search_runs;

CREATE TABLE search_results (
    run_id bigint NOT NULL REFERENCES search_runs,
    position integer NOT NULL CHECK (position BETWEEN 1 AND 200),
    track_id bigint NOT NULL CHECK (track_id > 0),
    name text NOT NULL,
    bundle_id text NOT NULL,
    artist text NOT NULL,
    PRIMARY KEY (run_id, position)
);
CREATE INDEX search_results_app ON search_results(track_id, run_id DESC);
CREATE INDEX http_responses_throttle ON http_responses(received_at) WHERE status = 429;

-- One durable gate for every call to Apple, including retries.
CREATE TABLE apple_budget (
    id integer PRIMARY KEY CHECK (id=1),
    next_at timestamptz NOT NULL
);
INSERT INTO apple_budget VALUES (1, now());
ALTER TABLE search_runs ADD COLUMN retry_at timestamptz,
    ADD COLUMN job_id bigint;
CREATE INDEX search_errors ON search_runs(scheduled_at) WHERE state IN ('failed','invalid');
CREATE INDEX http_recent ON http_responses(received_at DESC);
