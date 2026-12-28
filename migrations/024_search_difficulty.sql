-- Immutable measurements. A later product page can refine a score, never
-- rewrite the ranking or the estimate made at search time.
CREATE TABLE search_difficulty (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id bigint NOT NULL REFERENCES search_runs,
    formula smallint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    difficulty smallint CHECK (difficulty BETWEEN 0 AND 100),
    difficulty_max smallint CHECK (difficulty_max BETWEEN difficulty AND 100),
    top1_difficulty smallint CHECK (top1_difficulty BETWEEN 0 AND 100),
    top1_max smallint CHECK (top1_max BETWEEN top1_difficulty AND 100),
    evidence jsonb NOT NULL
);
CREATE INDEX difficulty_latest ON search_difficulty(run_id, formula, id DESC);
CREATE TABLE difficulty_pending (
    run_id bigint PRIMARY KEY REFERENCES search_runs,
    due_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX difficulty_due ON difficulty_pending(due_at,run_id);
INSERT INTO difficulty_pending(run_id,due_at)
SELECT r.id,least(h.received_at,now()) FROM search_runs r
JOIN http_responses h ON h.attempt_id=r.attempt_id WHERE r.state='done';

-- One sample per physical search, independent of replays and score revisions.
CREATE TABLE difficulty_samples (
    run_id bigint PRIMARY KEY REFERENCES search_runs,
    country text NOT NULL, locale text NOT NULL, term text NOT NULL,
    observed_at timestamptz NOT NULL,
    signatures text[] NOT NULL, apps bigint[] NOT NULL
);
CREATE INDEX difficulty_spelling ON difficulty_samples USING gin(signatures);
CREATE INDEX difficulty_history ON difficulty_samples(country,locale,term,observed_at DESC);

CREATE TABLE subtitle_requests (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    track_id bigint NOT NULL, country text NOT NULL, locale text NOT NULL,
    title text NOT NULL, version text NOT NULL, url text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    state text NOT NULL DEFAULT 'queued' CHECK(state IN ('queued','processing','done','invalid','failed')),
    attempt_id bigint REFERENCES http_responses,
    retry_at timestamptz, job_id bigint,
    FOREIGN KEY (country,locale) REFERENCES apple_storefront_locales
);
CREATE INDEX subtitle_cache ON subtitle_requests(track_id,country,locale,created_at DESC);
CREATE INDEX subtitle_active ON subtitle_requests(id) WHERE state IN ('queued','processing');
ALTER TABLE http_attempts ADD COLUMN subtitle_id bigint REFERENCES subtitle_requests,
    DROP CONSTRAINT http_attempts_source,
    ADD CONSTRAINT http_attempts_source CHECK (num_nonnulls(run_id,lookup_run_id,ads_run_id,subtitle_id)=1);
CREATE INDEX subtitle_attempts ON http_attempts(subtitle_id,id) WHERE subtitle_id IS NOT NULL;

CREATE TABLE app_subtitles (
    request_id bigint PRIMARY KEY REFERENCES subtitle_requests,
    attempt_id bigint NOT NULL UNIQUE REFERENCES http_responses,
    observed_at timestamptz NOT NULL,
    language text NOT NULL, subtitle text NOT NULL
);
CREATE TABLE search_subtitles (
    run_id bigint REFERENCES search_runs,
    request_id bigint REFERENCES subtitle_requests,
    PRIMARY KEY(run_id,request_id)
);
CREATE INDEX subtitle_consumers ON search_subtitles(request_id,run_id);
