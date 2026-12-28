-- Hiding a search never removes its cache, history or schedule.
ALTER TABLE search_watches ADD COLUMN hidden_from_searches boolean NOT NULL DEFAULT false;
