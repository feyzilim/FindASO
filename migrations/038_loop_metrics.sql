-- Bound the page-arrival count by market and time. The request ID joins
-- the durable loop owner once, even across retries and later manual joins.
CREATE INDEX loop_page_arrivals ON subtitle_requests(country,locale,created_at) INCLUDE(id);

-- Each key starts waiting when its source is published into this intake.
-- Initially all times are ready_at, also the earliest evidence available
-- for pre-038 rows. Only replacements need separate times for surviving
-- keys. Handle older binaries that do not write this new column.
ALTER TABLE loop_ready_sources ADD COLUMN word_since timestamptz[];

CREATE FUNCTION preserve_loop_word_times() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    NEW.word_since := NULL;
    IF cardinality(OLD.word_keys)>0 AND cardinality(NEW.word_keys)>0
       AND OLD.word_refs=ARRAY[OLD.source_id,OLD.description_id,OLD.subtitle_id]
       AND NEW.word_refs=ARRAY[NEW.source_id,NEW.description_id,NEW.subtitle_id] THEN
        IF OLD.word_keys=NEW.word_keys THEN
            NEW.word_since := coalesce(OLD.word_since,array_fill(OLD.ready_at,ARRAY[cardinality(OLD.word_keys)]));
        ELSE
            -- Match by key, never by position. Dropped words lose their
            -- clock, even if another word in the same source survives.
            SELECT CASE WHEN count(o.first_at)>0 THEN array_agg(coalesce(o.first_at,NEW.ready_at) ORDER BY n.ord) END
            INTO NEW.word_since
            FROM unnest(NEW.word_keys) WITH ORDINALITY n(k,ord)
            LEFT JOIN (
                SELECT k,min(coalesce(since_at,OLD.ready_at)) AS first_at
                FROM unnest(OLD.word_keys,OLD.word_since) w(k,since_at) GROUP BY k
            ) o USING(k);
        END IF;
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER loop_word_times BEFORE UPDATE OF word_keys,word_refs,source_id,description_id,subtitle_id
    ON loop_ready_sources FOR EACH ROW EXECUTE FUNCTION preserve_loop_word_times();
