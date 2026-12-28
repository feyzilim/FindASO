-- Read-only validation. Pass psql -v country=US -v locale=en-US. Select one starting observation per actual watch.
-- Compare predictions on the same starting apps. No extra storefront calls.
WITH measurements AS MATERIALIZED (
    SELECT DISTINCT ON (coalesce(w.alias_of,w.id), (h.received_at AT TIME ZONE 'UTC')::date)
        coalesce(w.alias_of,w.id) AS watch, r.id, h.received_at AS at_time,
        d.evidence, d.difficulty_score, d.difficulty, d.difficulty_max, d.top1_difficulty, d.top1_max,
        (d.evidence->>'covered')::int=10 AS complete,
        coalesce(d.evidence->>'signal'='name',false) AS possible_brand
    FROM search_watches w JOIN search_runs r ON r.watch_id=w.id
    JOIN http_responses h ON h.attempt_id=r.attempt_id
    JOIN LATERAL (
        SELECT * FROM search_difficulty kd WHERE kd.run_id=r.id AND kd.formula=2
        -- Do not use subsequent page observations to predict earlier events.
        AND NOT EXISTS (SELECT FROM jsonb_array_elements(kd.evidence->'rivals') item
            WHERE (item->>'subtitle_at')::timestamptz>h.received_at)
        ORDER BY kd.id LIMIT 1
    ) d ON true
    WHERE w.country=upper(:'country') AND w.locale=:'locale' AND d.difficulty IS NOT NULL
    ORDER BY 1,(h.received_at AT TIME ZONE 'UTC')::date,at_time,r.id
), starts AS (
    SELECT DISTINCT ON (watch) * FROM measurements ORDER BY watch,at_time LIMIT 50
), cohort AS (
    SELECT s.*, z.track_id, z.position FROM starts s
    JOIN search_results z ON z.run_id=s.id AND z.position<=50
    WHERE NOT EXISTS (SELECT FROM search_results dupe WHERE dupe.run_id=z.run_id
        AND dupe.track_id=z.track_id AND dupe.position<z.position)
), trajectory AS (
    SELECT c.id,c.track_id,m.at_time,c.at_time AS baseline,
        array_position(sample.apps,c.track_id) AS rank,
        lag(array_position(sample.apps,c.track_id)) OVER (
            PARTITION BY c.id,c.track_id ORDER BY m.at_time) AS previous
    FROM cohort c JOIN measurements m ON m.watch=c.watch AND m.at_time>c.at_time
        AND m.at_time<=c.at_time+interval '28 days'
    JOIN difficulty_samples sample ON sample.run_id=m.id
), outcomes AS (
    SELECT id,track_id,
        bool_or(rank IS NOT NULL AND previous IS NOT NULL) AS entered,
        bool_and(rank IS NOT NULL) AS retained,
        bool_or(coalesce(rank=1,false)) AS led
    FROM trajectory GROUP BY id,track_id
    HAVING count(*)>=2 AND max(at_time-baseline)>=interval '27 days'
), comparison AS (
    SELECT c.watch,c.possible_brand,c.complete,kind,model,
        CASE WHEN pos=1 THEN first_score ELSE entry_score END AS score,success
    FROM cohort c LEFT JOIN outcomes o USING(id,track_id)
    CROSS JOIN LATERAL (VALUES
        ('entry',10,o.entered,c.position BETWEEN 11 AND 50),
        ('retention',10,o.retained,c.position<=10),
        ('leader',1,o.led,c.position BETWEEN 2 AND 10)
    ) task(kind,pos,eligible_result,eligible)
    CROSS JOIN LATERAL (SELECT task.eligible_result AS success) result
    CROSS JOIN LATERAL (VALUES
        ('ratings',(c.evidence->'ratings_only'->>'difficulty')::int,(c.evidence->'ratings_only'->>'top1_difficulty')::int),
        ('titles',(c.evidence->'titles_only'->>'difficulty')::int,(c.evidence->'titles_only'->>'top1_difficulty')::int),
        ('observed_mean',c.difficulty_score,NULL),
        ('v2_lower',c.difficulty,c.top1_difficulty),('v2_upper',c.difficulty_max,c.top1_max)
    ) predictor(model,entry_score,first_score)
    WHERE eligible AND (pos<>1 OR first_score IS NOT NULL)
)
SELECT kind,model,possible_brand,complete,least(4,score/20)*20 AS band_start,
    count(DISTINCT watch) AS keywords,count(*) AS candidates,count(success) AS evaluated,
    round(avg(success::int),3) AS success_rate
FROM comparison GROUP BY 1,2,3,4,5 ORDER BY 1,2,3,4,5;
