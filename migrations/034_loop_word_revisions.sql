-- One counter per writer and market. Archival, source publication and
-- generation never contend for the same counter or upgrade the intake lock.
-- The panel can read all three counters in its existing read-only snapshot.
CREATE TABLE loop_word_revisions (
    country text NOT NULL, locale text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('source','search','candidate')),
    revision bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (country,locale,kind),
    FOREIGN KEY (country,locale) REFERENCES loop_markets
);
INSERT INTO loop_word_revisions(country,locale,kind)
SELECT country,locale,kind FROM loop_markets
CROSS JOIN (VALUES ('source'),('search'),('candidate')) k(kind);

-- Old writers also invalidate the cache. Bump once per affected market
-- per statement, taking counter locks in the same order for bulk imports.
CREATE FUNCTION bump_loop_word_revisions() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
DECLARE
    market record;
    rounds bigint[];
BEGIN
    IF TG_TABLE_NAME='loop_ready_sources' THEN
        FOR market IN SELECT DISTINCT country,locale FROM changed ORDER BY 1,2 LOOP
            UPDATE loop_word_revisions SET revision=revision+1
            WHERE country=market.country AND locale=market.locale AND kind='source';
        END LOOP;
    ELSIF TG_TABLE_NAME='loop_search_inputs' THEN
        FOR market IN SELECT DISTINCT country,locale FROM changed WHERE valid OR TG_OP='UPDATE' ORDER BY 1,2 LOOP
            UPDATE loop_word_revisions SET revision=revision+1
            WHERE country=market.country AND locale=market.locale AND kind='search';
        END LOOP;
    ELSE
        -- A history entry can become a single word via ON CONFLICT UPDATE.
        -- A change of job state alone does not affect word membership.
        IF TG_OP='UPDATE' THEN
            SELECT array_agg(DISTINCT n.round_id) INTO rounds
            FROM changed n JOIN prior o USING(id)
            WHERE (n.depth=1 OR o.depth=1) AND (n.depth,n.keyword_key) IS DISTINCT FROM (o.depth,o.keyword_key);
        ELSE
            SELECT array_agg(DISTINCT round_id) INTO rounds FROM changed WHERE depth=1;
        END IF;
        FOR market IN SELECT DISTINCT country,locale FROM loop_rounds WHERE id=ANY(rounds) ORDER BY 1,2 LOOP
            UPDATE loop_word_revisions SET revision=revision+1
            WHERE country=market.country AND locale=market.locale AND kind='candidate';
        END LOOP;
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER loop_words_source_insert AFTER INSERT ON loop_ready_sources
    REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
CREATE TRIGGER loop_words_source_update AFTER UPDATE ON loop_ready_sources
    REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
CREATE TRIGGER loop_words_source_delete AFTER DELETE ON loop_ready_sources
    REFERENCING OLD TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
CREATE TRIGGER loop_words_search_insert AFTER INSERT ON loop_search_inputs
    REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
CREATE TRIGGER loop_words_search_update AFTER UPDATE ON loop_search_inputs
    REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
CREATE TRIGGER loop_words_search_delete AFTER DELETE ON loop_search_inputs
    REFERENCING OLD TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
CREATE TRIGGER loop_words_candidate_insert AFTER INSERT ON loop_candidates
    REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
CREATE TRIGGER loop_words_candidate_update AFTER UPDATE ON loop_candidates
    REFERENCING OLD TABLE AS prior NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
CREATE TRIGGER loop_words_candidate_delete AFTER DELETE ON loop_candidates
    REFERENCING OLD TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION bump_loop_word_revisions();
