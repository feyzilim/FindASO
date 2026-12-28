-- The physical clock stays compatible with 029. Each kind has a separate
-- last grant per storefront so a subtitle cannot consume its search turn.
ALTER TABLE loop_turns
    ADD COLUMN search_slot bigint NOT NULL DEFAULT 0,
    ADD COLUMN lookup_slot bigint NOT NULL DEFAULT 0,
    ADD COLUMN page_slot bigint NOT NULL DEFAULT 0;
ALTER TABLE loop_settings ADD COLUMN search_share smallint NOT NULL DEFAULT 60
    CHECK (search_share IN (20,33,60));

-- S = Search, L = Lookup, P = product page. Read the ring starting at the
-- next physical grant. Skip absent kinds without accumulating future debt.
CREATE VIEW loop_kind_order AS
WITH weights AS (
    SELECT CASE search_share WHEN 20 THEN 'SPLPPSPPLP'
                             WHEN 33 THEN 'SPLSPPSPLSPP'
                             ELSE 'SPSLSSPSSP' END AS pattern,
           (SELECT max(last_slot) FROM loop_turns) AS turn
    -- Bound the singleton even before ANALYZE. An unbounded cross join
    -- inflates the planner's estimate enough to JIT each small grant.
    FROM loop_settings LIMIT 1
), next AS (
    SELECT substr(pattern || pattern,1+(turn % length(pattern))::integer,length(pattern)) AS ring
    FROM weights
)
SELECT t.country,t.locale,k.kind,k.phase,k.slot,
       max(k.slot) OVER (PARTITION BY k.kind,t.country) AS country_slot,
       strpos(next.ring,k.letter) AS preference
FROM loop_turns t CROSS JOIN next CROSS JOIN LATERAL (
    VALUES ('search_fetch','search','S',t.search_slot),
           ('lookup_fetch','lookup','L',t.lookup_slot),
           ('product_subtitle','subtitle','P',t.page_slot)
) AS k(kind,phase,letter,slot);

-- Re-evaluate only unsubmitted work. Keep submitted and delayed requests,
-- immutable intake snapshots, and all raw observations intact.
UPDATE loop_detail_tasks SET phase='inspect'
WHERE phase IN ('lookup','subtitle') OR (phase='done' AND NOT published);
CREATE INDEX loop_publish_text ON loop_detail_tasks(country,locale,track_id)
    WHERE NOT published AND word_keys IS NOT NULL AND phase<>'inspect';
CREATE INDEX loop_due_by_kind ON loop_detail_tasks(country,locale,phase,priority DESC,since,track_id)
    WHERE phase IN ('lookup','subtitle');
