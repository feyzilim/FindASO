-- Seeded from the embedded Apple snapshot in the same migration transaction.
CREATE TABLE apple_storefront_locales (
    country text NOT NULL CHECK (length(country)=2),
    iso3 text NOT NULL CHECK (length(iso3)=3),
    name text NOT NULL,
    locale text NOT NULL,
    is_default boolean NOT NULL,
    search_lang text NOT NULL,
    snapshot_date date NOT NULL,
    PRIMARY KEY (country,locale),
    UNIQUE(country,search_lang)
);
CREATE UNIQUE INDEX apple_default_locale ON apple_storefront_locales(country) WHERE is_default;

-- The old language and result_limit describe how the original watch was created.
-- Preserve those and its unique constraint for historical IDs.
ALTER TABLE search_watches
    DROP CONSTRAINT search_watches_language_check,
    ADD CONSTRAINT watch_lang_format CHECK (language='' OR language ~ '^[a-z]{2,3}_[a-z]{2}$'),
    ADD COLUMN keyword_key text,
    ADD COLUMN locale text,
    ADD COLUMN requested_locale text,
    ADD COLUMN scheduled_limit integer CHECK (scheduled_limit BETWEEN 1 AND 200),
    ADD COLUMN alias_of bigint REFERENCES search_watches(id),
    ADD FOREIGN KEY (country,locale) REFERENCES apple_storefront_locales(country,locale);

ALTER TABLE search_runs
    ADD COLUMN requested_locale text,
    ADD COLUMN language text,
    ADD COLUMN result_limit integer CHECK (result_limit BETWEEN 1 AND 200),
    ADD COLUMN reuse_until timestamptz;
ALTER TABLE http_responses
    ADD COLUMN fresh_until timestamptz,
    ADD COLUMN cache_control text,
    ADD COLUMN content_language text;
