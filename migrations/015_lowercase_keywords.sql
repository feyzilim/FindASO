-- The pre-localization unique constraint also covered historical aliases.
-- Multiple stored spellings can now have identical text. The canonical
-- identity is keyword_key + country + locale, independent of result_limit.
-- Rebuild its index in the same transaction after the Unicode backfill.
ALTER TABLE search_watches DROP CONSTRAINT search_watches_term_country_language_result_limit_key;
DROP INDEX search_keyword_locale;

-- Filtered Ads cache entries can be reused across the spelling change.
CREATE INDEX ads_recent_filtered ON ads_runs(created_at DESC)
    WHERE query ? 'term' AND state IN ('processing','done');
