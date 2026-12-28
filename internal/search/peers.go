package search

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
)

type peer struct {
	Seed, Name, Description, Developer string
	ID                                 int64
}

// Only original discoveries may seed expansion. A generated term can
// supply a rank but cannot recursively grow the search graph.
func (d Discovery) archivedPeers(ctx context.Context, tx pgx.Tx, title string) ([]peer, error) {
	var brands []string
	for _, part := range strings.Split(title, ":") {
		if words := strings.Fields(part); len(words) == 1 {
			brands = append(brands, d.lowercase(words[0]))
		}
	}
	rows, err := tx.Query(ctx, discoveryMeasurements+`, seeds AS (
 SELECT w.term,r.attempt_id,min(hit.position) AS pos
 FROM measured r JOIN app_discovery_searches a ON a.track_id=$1 AND a.run_id=r.run_id
 JOIN search_watches w ON w.id=r.watch_id
 JOIN search_results hit ON hit.run_id=r.id AND hit.track_id=a.track_id
 WHERE r.state='done'
 AND hit.position<=50 AND a.reason IN ('title','title_ads','description','description_ads')
 AND NOT EXISTS (SELECT FROM unnest($4::text[]) b WHERE strpos(w.term,b)>0 AND NOT EXISTS (
 SELECT FROM search_results y WHERE y.run_id=r.id AND y.track_id<>$1 AND y.position<=20 AND strpos(lower(y.name),b)>0))
 AND EXISTS(SELECT FROM search_results x WHERE x.run_id=r.id AND x.track_id<>$1 AND x.position<=20)
 GROUP BY w.term,r.attempt_id ORDER BY pos,w.term,r.attempt_id DESC LIMIT 8
 )
 SELECT seeds.term,o.track_id,v.metadata FROM seeds
 JOIN app_observations o ON o.attempt_id=seeds.attempt_id
 JOIN app_versions v ON v.id=o.version_id
 JOIN search_runs r ON r.attempt_id=seeds.attempt_id
 JOIN search_results s ON s.run_id=r.id AND s.track_id=o.track_id
 WHERE s.position<=20 AND o.track_id<>$1 AND o.country=$2 AND o.locale=$3
 ORDER BY seeds.pos,seeds.term,s.position`, d.TrackID, d.Country, d.Locale, brands)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []peer
	for rows.Next() {
		var p peer
		var raw []byte
		if err := rows.Scan(&p.Seed, &p.ID, &raw); err != nil {
			return nil, err
		}
		var m struct {
			TrackName, Description string
			ArtistID               json.Number
		}
		if json.Unmarshal(raw, &m) != nil || !discoveryText(m.TrackName) {
			continue
		}
		p.Name = m.TrackName
		p.Developer = m.ArtistID.String()
		if usableDescription(m.Description) {
			p.Description = m.Description
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d Discovery) saveCandidates(ctx context.Context, tx pgx.Tx, list []candidate) error {
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH input AS (
 SELECT * FROM jsonb_to_recordset($4::jsonb) AS x(keyword_key text,term text,discovery_score int,sources jsonb)
 ), saved AS (
 INSERT INTO keyword_candidates AS k(track_id,country,locale,keyword_key,term,discovery_score,current_sources)
 SELECT $1,$2,$3,keyword_key,term,discovery_score,sources FROM input ORDER BY keyword_key
 ON CONFLICT(track_id,country,locale,keyword_key) DO UPDATE SET term=excluded.term,discovery_score=excluded.discovery_score,current_sources=excluded.current_sources
 WHERE k.run_id IS NULL RETURNING id,keyword_key)
 INSERT INTO keyword_candidate_sources(candidate_id,source)
 SELECT saved.id,s.source FROM saved JOIN input USING(keyword_key)
 CROSS JOIN LATERAL jsonb_array_elements_text(input.sources) AS s(source)
 ON CONFLICT DO NOTHING`, d.TrackID, d.Country, d.Locale, data)
	return err
}
