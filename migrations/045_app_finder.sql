-- Typeahead requests must never become watches, ranking samples or Ads inputs.
CREATE TABLE app_finder_requests (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    term text NOT NULL,
    country text NOT NULL,
    locale text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    state text NOT NULL DEFAULT 'fetching' CHECK (state IN ('fetching','processing','failed','done')),
    reuse_until timestamptz,
    results json,
    CHECK ((state='done')=(results IS NOT NULL)),
    FOREIGN KEY (country,locale) REFERENCES apple_storefront_locales
);
CREATE INDEX app_finder_key ON app_finder_requests(country,locale,term,id DESC);
ALTER TABLE http_attempts ADD COLUMN finder_id bigint REFERENCES app_finder_requests,
    DROP CONSTRAINT http_attempts_source,
    ADD CONSTRAINT http_attempts_source CHECK (num_nonnulls(run_id,lookup_run_id,ads_run_id,subtitle_id,finder_id)=1);
CREATE UNIQUE INDEX finder_attempt ON http_attempts(finder_id) WHERE finder_id IS NOT NULL;
