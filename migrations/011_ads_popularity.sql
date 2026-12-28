-- One explicit read of one Ads report page. No token, client key or account
-- number in the archive. The digest scopes cache reuse to the chosen account.
CREATE TABLE ads_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    request_key bytea NOT NULL CHECK (octet_length(request_key)=32),
    query jsonb NOT NULL,
    request_body json NOT NULL,
    state text NOT NULL DEFAULT 'fetching'
        CHECK (state IN ('fetching','processing','done','invalid','failed')),
    attempt_id bigint UNIQUE REFERENCES http_responses,
    rate_limit bigint,
    remaining bigint,
    reset_seconds bigint,
    resume_at timestamptz,
    row_count integer,
    total_count bigint,
    error_message text NOT NULL DEFAULT '',
    CHECK ((state='fetching') = (attempt_id IS NULL)),
    CHECK ((state='done') = (row_count IS NOT NULL))
);
CREATE INDEX ads_cached ON ads_runs(request_key,created_at DESC) WHERE state IN ('processing','done');
CREATE INDEX ads_wait ON ads_runs(resume_at) WHERE resume_at IS NOT NULL;
ALTER TABLE http_attempts
    ADD COLUMN ads_run_id bigint UNIQUE REFERENCES ads_runs,
    DROP CONSTRAINT http_attempts_check,
    ADD CONSTRAINT http_attempts_source CHECK (num_nonnulls(run_id,lookup_run_id,ads_run_id)=1);

-- Preserve every observation even if a later report revises the same month.
CREATE TABLE ads_popularity (
    run_id bigint NOT NULL REFERENCES ads_runs,
    row_number integer NOT NULL CHECK (row_number>0),
    country text NOT NULL,
    month text NOT NULL,
    genre text NOT NULL,
    term text NOT NULL,
    keyword_key text NOT NULL,
    rank_in_genre integer CHECK (rank_in_genre > 0),
    genre_score smallint CHECK (genre_score BETWEEN 1 AND 100),
    score smallint CHECK (score BETWEEN 1 AND 100),
    tier smallint CHECK (tier BETWEEN 1 AND 5),
    PRIMARY KEY(run_id,row_number)
);
CREATE INDEX ads_keyword_month ON ads_popularity(country,keyword_key,month DESC);
