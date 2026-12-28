-- Pre-021 binaries always request 40. Keep those generations as knowledge,
-- but never reuse them as the response to a new 100-term request.
ALTER TABLE discovery_ai_runs
  ADD COLUMN suggestion_limit integer NOT NULL DEFAULT 40 CHECK (suggestion_limit > 0);
