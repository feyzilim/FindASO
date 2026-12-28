-- A calendar entry only exists after an explicit once/enable request.
-- Capture the Lookup jobs for each pass, so a restart resumes the same work.
CREATE TABLE discovery_plans (
    country text NOT NULL,
    locale text NOT NULL,
    mode text NOT NULL CHECK (mode IN ('once','daily','off')),
    batch_size integer NOT NULL CHECK (batch_size BETWEEN 1 AND 50),
    next_at timestamptz,
    lookup_run_ids bigint[],
    passes bigint NOT NULL DEFAULT 0 CHECK (passes >= 0),
    last_planned_at timestamptz,
    last_search_count integer,
    missing_titles bigint[],
    PRIMARY KEY (country,locale),
    FOREIGN KEY (country,locale) REFERENCES apple_storefront_locales,
    CHECK ((mode='off') = (next_at IS NULL))
);

-- Keep why we searched separate from who actually appeared in the results.
CREATE TABLE discovery_searches (
    run_id bigint PRIMARY KEY REFERENCES search_runs,
    reason text NOT NULL,
    suggested_for bigint[] NOT NULL CHECK (cardinality(suggested_for)>0),
    ads_run_id bigint REFERENCES ads_runs,
    score smallint CHECK (score BETWEEN 1 AND 100)
);
CREATE INDEX ads_country_month ON ads_popularity(country,month DESC,keyword_key);
CREATE INDEX discovery_watches ON search_watches(country,locale,keyword_key) WHERE alias_of IS NULL;
