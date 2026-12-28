-- Associate old watches with a storefront context without inventing a sent
-- language, a requested locale, or response headers for past measurements.
UPDATE search_watches w SET locale=l.locale
FROM apple_storefront_locales l
WHERE w.country=l.country AND ((w.language='' AND l.is_default) OR w.language=l.search_lang);
UPDATE search_watches SET scheduled_limit=result_limit,
    requested_locale=CASE WHEN language='' THEN '' ELSE locale END,
    interval_seconds=CASE WHEN interval_seconds>0 THEN greatest(interval_seconds,86400) ELSE 0 END;
UPDATE search_watches SET active=false, next_at=NULL WHERE locale IS NULL;
UPDATE search_runs r SET result_limit=w.result_limit, language=w.language
FROM search_watches w WHERE w.id=r.watch_id;
UPDATE search_runs r SET reuse_until=h.received_at+interval '24 hours'
FROM http_responses h WHERE h.attempt_id=r.attempt_id AND h.status=200 AND h.error_message='';

-- Consolidate overlapping schedules while keeping old measurements and IDs.
WITH grouped AS (
    SELECT id,first_value(id) OVER (PARTITION BY keyword_key,country,locale
        ORDER BY active DESC,result_limit DESC,id) AS keep_id
    FROM search_watches WHERE locale IS NOT NULL
)
UPDATE search_watches w SET alias_of=g.keep_id,active=false,next_at=NULL
FROM grouped g WHERE w.id=g.id AND w.id<>g.keep_id;
CREATE UNIQUE INDEX search_keyword_locale ON search_watches(keyword_key,country,locale) WHERE alias_of IS NULL;
CREATE INDEX search_canonical ON search_watches((coalesce(alias_of,id)));
CREATE INDEX search_cached ON search_runs(watch_id,reuse_until DESC) WHERE state='done';

WITH limits AS (
    SELECT coalesce(w.alias_of,w.id) AS owner,max(r.reuse_until) AS until_at
    FROM search_runs r JOIN search_watches w ON w.id=r.watch_id WHERE r.state='done' GROUP BY 1
)
UPDATE search_watches w SET next_at=greatest(next_at,l.until_at)
FROM limits l WHERE w.id=l.owner AND w.active;
-- Old queued jobs may share a valid observation. Leave completed records intact.
UPDATE search_runs r SET state='failed',error_message='legacy job superseded by storefront policy'
FROM search_watches w WHERE w.id=r.watch_id AND r.state='queued' AND
    (w.alias_of IS NOT NULL OR w.locale IS NULL OR EXISTS (
      SELECT FROM search_runs s JOIN search_watches k ON k.id=s.watch_id
      WHERE coalesce(k.alias_of,k.id)=w.id AND (s.state='processing' OR (s.state='done' AND s.reuse_until>now()))));
UPDATE search_runs r SET language=l.search_lang, requested_locale=w.requested_locale
FROM search_watches w JOIN apple_storefront_locales l ON l.country=w.country AND l.locale=w.locale
WHERE r.watch_id=w.id AND r.state='queued' AND NOT EXISTS (SELECT FROM http_attempts a WHERE a.run_id=r.id);
