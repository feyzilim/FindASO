-- Existing schedules and in-flight searches have no explicit consent.
-- Keep lookup_planned_at and any already submitted Lookup jobs intact.
ALTER TABLE search_watches ADD COLUMN auto_lookup boolean NOT NULL DEFAULT false;
ALTER TABLE search_runs ADD COLUMN auto_lookup boolean NOT NULL DEFAULT false;
