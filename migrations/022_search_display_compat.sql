-- Pre-022 workers scan this legacy column into a non-null integer on
-- refresh. Keep them rollback-safe without changing any historical rows.
-- The current application never reads or writes this preference.
ALTER TABLE search_watches ALTER COLUMN scheduled_limit SET DEFAULT 200;
