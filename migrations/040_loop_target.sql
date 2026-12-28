-- NULL/NULL retains the original all-market behavior, including on upgrade.
ALTER TABLE loop_settings
    ADD COLUMN target_country text,
    ADD COLUMN target_locale text,
    ADD FOREIGN KEY (target_country,target_locale) REFERENCES loop_markets(country,locale) MATCH FULL;

-- Ownership is global (loop_waiting). Scheduling and quota order are scoped.
CREATE VIEW loop_active_markets AS
    SELECT m.country,m.locale FROM loop_markets m CROSS JOIN loop_settings s
    WHERE s.enabled AND (s.target_country IS NULL OR
        (m.country,m.locale)=(s.target_country,s.target_locale));
CREATE VIEW loop_active_waiting AS
    SELECT w.* FROM loop_waiting w JOIN loop_active_markets USING(country,locale);

-- A large backlog in parked markets must not delay inspection in a new one.
CREATE INDEX loop_unindexed_market ON loop_detail_events(country,locale,attempt_id)
    WHERE indexed_at IS NULL;
CREATE INDEX loop_inspect_market ON loop_detail_tasks(country,locale,priority DESC,since,track_id)
    WHERE phase='inspect';
