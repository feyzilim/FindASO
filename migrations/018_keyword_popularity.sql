-- The monthly report lists about 500 terms per genre. A second explicit
-- request asks Apple Ads for the current score of chosen terms in one
-- storefront. It reuses ads_runs unchanged: such a run stores a "terms" list
-- in query, which a report never has. Earlier versions keep working.

-- One row per requested term that Apple answered. Repeated observations of
-- the same value are kept. observed_at repeats the archived receipt time.
CREATE TABLE ads_keyword_popularity (
    run_id bigint NOT NULL REFERENCES ads_runs,
    row_number integer NOT NULL CHECK (row_number>0),
    country text NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
    observed_at timestamptz NOT NULL,
    term text NOT NULL,
    keyword_key text NOT NULL,
    score smallint CHECK (score BETWEEN 0 AND 100),
    PRIMARY KEY(run_id,row_number)
);
CREATE INDEX ads_keyword_latest ON ads_keyword_popularity(country,keyword_key,observed_at DESC,run_id DESC);
