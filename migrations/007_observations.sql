-- A byte-identical app object can be reused even after intervening changes.
-- json accepts escaped NULs and preserves the provider's numeric precision.
CREATE TABLE app_versions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    track_id bigint NOT NULL CHECK (track_id > 0),
    body_sha256 bytea NOT NULL CHECK (octet_length(body_sha256) = 32),
    metadata json NOT NULL CHECK (json_typeof(metadata) = 'object'),
    UNIQUE (track_id, body_sha256)
);

-- Every physical response is a new observation, including repeated values
-- and IDs missing from a valid lookup. Keep the series in receipt order.
CREATE TABLE app_observations (
    attempt_id bigint NOT NULL REFERENCES http_responses,
    track_id bigint NOT NULL CHECK (track_id > 0),
    country text NOT NULL,
    locale text NOT NULL,
    received_at timestamptz NOT NULL,
    watch_id bigint REFERENCES search_watches,
    source text GENERATED ALWAYS AS (CASE WHEN watch_id IS NULL THEN 'lookup' ELSE 'search' END) STORED,
    version_id bigint REFERENCES app_versions,
    PRIMARY KEY (attempt_id, track_id),
    FOREIGN KEY (country, locale) REFERENCES apple_storefront_locales,
    CHECK (watch_id IS NULL OR version_id IS NOT NULL)
);

CREATE INDEX app_latest ON app_observations
    (track_id, country, locale, source, received_at DESC, attempt_id DESC);
CREATE INDEX app_search_history ON app_observations
    (track_id, country, locale, watch_id, received_at, attempt_id) WHERE watch_id IS NOT NULL;
