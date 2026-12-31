package search

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/ads"
	"findaso/internal/apple"
)

// A successful filtered lookup, a missing page or an empty report cannot
// establish country coverage. Use the most recent receipt at each offset.
// Every report needs an explicit total or a subsequent empty page.
const completeReports = `
 WITH pages AS (
 SELECT DISTINCT ON (query->>'country',query->>'month',(query->>'offset')::bigint)
 query->>'country' AS country,query->>'month' AS month,(query->>'offset')::bigint AS start_at,
 row_count AS n,total_count
 FROM ads_runs a JOIN http_responses h ON h.attempt_id=a.attempt_id WHERE a.state='done' AND NOT (query ?| ARRAY['term','genre','terms'])
 AND query->>'limit'='5000' 
 ORDER BY query->>'country',query->>'month',(query->>'offset')::bigint,h.received_at DESC,h.attempt_id DESC
 ), boundaries AS (
 SELECT *,lag(start_at+n,1,0::bigint) OVER (PARTITION BY country,month ORDER BY start_at) AS expected
 FROM pages
 ), complete AS (
 SELECT country,month FROM boundaries GROUP BY country,month
 HAVING bool_and(start_at=expected) AND sum(n)>0
 AND (bool_or(n=0) OR max(total_count)=sum(n))
 AND coalesce(bool_and(n BETWEEN 0 AND 5000),false)
 AND (count(total_count)=0 OR (min(total_count)=sum(n) AND max(total_count)=sum(n)))
 )
 SELECT country,max(month) AS month FROM complete GROUP BY country`

// Keep historical observations and display policy separate. A local
// placeholder must never enter ads_popularity or discovery scoring.
// popularity_source tells the monthly report ('report') from a direct answer
// for the term ('keyword'). Only the report establishes country coverage.
const popularityFields = `
 pop.month AS popularity_month,pop.score AS popularity_score,pop.run_id AS popularity_run_id,
 pop.source AS popularity_source,pop.observed_at AS popularity_observed_at,
 coverage.month AS popularity_coverage_month,
 CASE WHEN pop.score IS NOT NULL THEN 'measured'
      WHEN pop.run_id IS NOT NULL THEN 'unscored'
      WHEN coverage.month IS NOT NULL THEN 'not_listed'
      ELSE 'unknown' END AS popularity_status`

// The newest observation wins: a report counts for its month, a direct
// answer for the UTC month it was received in. Within one month a scored
// value beats an unscored one, then the report beats the direct answer.
const popularityJoin = `
 LEFT JOIN (` + completeReports + `) coverage ON coverage.country=w.country
 LEFT JOIN LATERAL (
 SELECT c.month,c.score,c.genre,c.rank_in_genre,c.run_id,c.source,c.observed_at FROM (
 (SELECT p.month,p.score,p.genre,p.rank_in_genre,p.run_id,'report' AS source,NULL::timestamptz AS observed_at
 FROM ads_popularity p JOIN ads_runs a ON a.id=p.run_id AND a.state='done'
 JOIN http_responses h ON h.attempt_id=a.attempt_id
 WHERE p.country=w.country AND p.keyword_key=w.keyword_key
 ORDER BY p.month DESC,h.received_at DESC,h.attempt_id DESC,p.row_number LIMIT 1)
 UNION ALL
 (SELECT to_char(k.observed_at AT TIME ZONE 'UTC','YYYY-MM'),k.score,NULL,NULL,k.run_id,'keyword',k.observed_at
 FROM ads_keyword_popularity k
 WHERE k.country=w.country AND k.keyword_key=w.keyword_key
 ORDER BY k.observed_at DESC,k.run_id DESC,k.row_number LIMIT 1)
 ) c ORDER BY c.month DESC,(c.score IS NULL),(c.source<>'report') LIMIT 1
 ) pop ON true `

// sessionMaxAge is how old a direct answer may get before the saved Apple
// Ads session asks again.
const sessionMaxAge = 7 * 24 * time.Hour

// One watch per country and folded keyword, independent of locale and of the
// Search job's outcome. A generated suggestion alone has no search_watch.
// For partial answers count the omitted terms as asked too. A completely
// empty answer, on the other hand, must not suppress a retry.
const keywordObservations = `
 WITH partial AS (
   SELECT a.query->>'country' AS country,t.term,max(h.received_at) AS seen
   FROM ads_runs a JOIN http_responses h ON h.attempt_id=a.attempt_id
   CROSS JOIN LATERAL jsonb_array_elements_text(a.query->'terms') AS t(term)
   WHERE a.state='done' AND a.query ? 'terms' AND a.row_count>0
     AND a.row_count<jsonb_array_length(a.query->'terms')
     AND ($1='' OR a.query->>'country'=$1)
     AND ($1<>'' OR h.received_at>=statement_timestamp()-make_interval(secs=>$2))
   GROUP BY 1,2
 ), unsupported AS (
   SELECT DISTINCT a.query->>'country' AS country
   FROM ads_runs a JOIN http_responses h ON h.attempt_id=a.attempt_id
   WHERE $1='' AND a.state='failed' AND a.query ? 'terms'
     AND a.error_message='unsupported_storefront'
     AND h.received_at>=statement_timestamp()-make_interval(secs=>$2)
     AND NOT EXISTS (
       SELECT FROM ads_runs ok JOIN http_responses okh ON okh.attempt_id=ok.attempt_id
       WHERE ok.state='done' AND ok.query ? 'terms' AND ok.row_count>0
         AND ok.query->>'country'=a.query->>'country'
         AND okh.received_at>h.received_at
     )
 ), watched AS (
   SELECT DISTINCT ON (w.country,w.keyword_key) w.country,w.keyword_key,w.term,w.id
   FROM search_watches w WHERE w.keyword_key IS NOT NULL AND w.alias_of IS NULL
     AND octet_length(w.term)<=200 AND ` + searchableWatchTerm + `
     AND (w.country=$1 OR ($1='' AND w.country NOT IN ('VE','YE') AND NOT EXISTS (SELECT FROM unsupported u WHERE u.country=w.country)))
   ORDER BY w.country,w.keyword_key,w.id
 ), observations AS (
   SELECT w.country,w.term,w.id,w.keyword_key,k.observed_at,greatest(p.seen,k.observed_at) AS seen
   FROM watched w
   LEFT JOIN LATERAL (
     SELECT observed_at FROM ads_keyword_popularity
     WHERE country=w.country AND keyword_key=w.keyword_key
     ORDER BY observed_at DESC,run_id DESC LIMIT 1
   ) k ON true
   LEFT JOIN partial p ON p.country=w.country
     AND p.term=regexp_replace(btrim(w.term),'\s+',' ','g')
 ) `

// Normal batches retain storefront fairness. With no due work, one
// historical score across all storefronts can refresh the web session.
// Skip recent single-term answers before LIMIT so a cache hit in one
// storefront cannot hide the next eligible keyword in that same market.
func (s *Service) SyncAdsSession(ctx context.Context) error {
	return s.Ads.SyncSession(ctx, s.AdsClient, func(ctx context.Context, probeDue bool) ([]ads.SessionBatch, error) {
		rows, err := s.pool.Query(ctx, keywordObservations+`
		 , ranked AS (
		   SELECT country,term,row_number() OVER (PARTITION BY country ORDER BY seen NULLS FIRST,id) AS n
		   FROM observations WHERE seen IS NULL OR seen<statement_timestamp()-make_interval(secs=>$2)
		 ), batches AS (
		   SELECT country,array_agg(term ORDER BY n) AS terms FROM ranked WHERE n<=$3 GROUP BY country
		 ), idle AS (
		   SELECT o.country,ARRAY[o.term] AS terms FROM observations o
		   WHERE $4 AND NOT EXISTS (SELECT FROM batches)
		     AND o.observed_at IS NOT NULL AND o.seen=o.observed_at
		     AND NOT EXISTS (
		       SELECT FROM ads_keyword_popularity k JOIN ads_runs a ON a.id=k.run_id
		       WHERE k.country=o.country AND k.keyword_key=o.keyword_key
		         AND k.observed_at>=statement_timestamp()-interval '24 hours'
		         AND a.created_at>statement_timestamp()-interval '24 hours'
		         AND a.state='done' AND jsonb_array_length(a.query->'terms')=1
		     )
		   ORDER BY o.observed_at,o.id LIMIT 1
		 )
		 SELECT country,terms,probe FROM (
		   SELECT country,terms,false AS probe FROM batches
		   UNION ALL SELECT country,terms,true FROM idle
		 ) work ORDER BY (SELECT max(a.id) FROM ads_runs a WHERE a.query ? 'terms' AND a.query->>'country'=work.country)
		   NULLS FIRST,array_length(work.terms,1) DESC,country`, "", sessionMaxAge.Seconds(), apple.MaxKeywordTerms, probeDue)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[ads.SessionBatch])
	})
}

// KeywordTargets is the explicit --watched command. It also allows manual
// requests in the two storefronts excluded from automatic calls.
func KeywordTargets(ctx context.Context, pool *pgxpool.Pool, country string, maxAge time.Duration, limit int) ([]string, error) {
	if country == "" {
		return nil, nil
	}
	rows, err := pool.Query(ctx, keywordObservations+`
	 SELECT term FROM observations WHERE seen IS NULL OR seen < statement_timestamp()-make_interval(secs => $2)
	 ORDER BY seen NULLS FIRST,id LIMIT $3`, country, maxAge.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
