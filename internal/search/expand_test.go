package search

import (
	"findaso/internal/apple"
	"findaso/internal/catalog"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestMetadataExpansion(t *testing.T) {
	for _, tc := range []struct{ locale, title, description, phrase string }{
		{"en-US", "Garden planner", "", "indoor garden"},
		{"pt-BR", "Estúdio", "Fotografia profissional.", "fotografia urbana"},
		{"tr", "IŞIK", "", "renkli ışık ayarı"},
		{"fr-FR", "Café", "", "cafe local"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			d := Discovery{Locale: tc.locale}
			peers := []peer{
				{"first", tc.phrase + ": Atlas", "", "10", 11},
				{"second", tc.phrase + " - Atlas", "", "10", 12},
				{"third", tc.phrase, "", "0", 13},
				{"fourth", tc.phrase, "", "", 14},
			}
			run := func() []candidate { return d.expand(tc.title, tc.description, nil, peers) }
			if slices.ContainsFunc(run(), func(c candidate) bool { return c.Term == tc.phrase }) {
				t.Fatal("unverified publishers")
			}
			peers[1].Developer = "20"
			before := slices.Clone(peers)
			got := run()
			if !reflect.DeepEqual(got, run()) || !slices.Equal(peers, before) {
				t.Fatal("unstable expansion or mutated input")
			}
			seen := map[string]candidate{}
			for _, c := range got {
				if _, ok := seen[c.Term]; ok || c.DiscoveryScore > 100 || len(c.Sources) == 0 || strings.Contains(c.Term, "atlas") {
					t.Fatal(c)
				}
				seen[c.Term] = c
			}
			c := seen[tc.phrase]
			if c.Reason != "peer" || !slices.Contains(c.Sources, "peer_title:11") || !slices.Contains(c.Sources, "peer_title:12") {
				t.Fatal(got)
			}
		})
	}
}

func TestExpansionBoundaries(t *testing.T) {
	d := Discovery{Locale: "pt-BR"}
	peers := []peer{
		{"atlas", "Atlas: mapas. guia para mapas", "mapas locais", "1", 11},
		{"atlas", "Atlas: mapas. guia para mapas", "mapas locais", "2", 12},
	}
	ai := &AIResult{State: "done", Terms: []string{"mapas", "mapas extras"}}
	got := d.expandWithAI("Mapas", "Você. Como. www.example.org", nil, peers, ai)
	if len(got) != 2 || got[0].Term != "mapas" || got[0].Reason != "title" || got[1].Reason != "ai" {
		t.Fatal(got)
	}
	if out := d.expand("Weather", "", nil, peers); len(out) != 1 || out[0].Term != "weather" {
		t.Fatal(out)
	}
}

func TestCandidatePlanArchive(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	d := Discovery{91, "BR", "pt-BR", 2}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	id := trackedSearch(t, s, apple.Query{Term: "fotógrafo online", Country: "BR", Locale: "pt-BR"}, 1, `{"resultCount":2,"results":[{"trackId":91,"kind":"software","trackName":"Demo"},{"trackId":92,"kind":"software","trackName":"Fotógrafo","artistId":5}]}`)
	_, err = s.pool.Exec(ctx, "INSERT INTO app_discovery_searches(track_id,run_id,reason) VALUES(91,$1,'title')", id)
	check(t, err)
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	check(t, s.Schedule(ctx))
	completeDiscoveryLookup(t, s, 1, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"Demo: Fotógrafo online","description":"Retratos em estúdio. Aquarelas."}]}`)
	p, err := s.PreviewDiscovery(ctx, d)
	check(t, err)
	if len(p.Candidates) != 2 {
		t.Fatal(p)
	}
	assertDB(t, s.pool, "SELECT count(*)=0 FROM keyword_candidates")
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, "SELECT EXISTS(SELECT FROM keyword_candidate_sources WHERE source='peer_title:92')")
	assertDB(t, s.pool, "SELECT count(*)>2 AND count(run_id)=2 FROM keyword_candidates")
	assertDB(t, s.pool, "SELECT count(*)=0 FROM keyword_candidates k WHERE NOT EXISTS(SELECT FROM keyword_candidate_sources WHERE candidate_id=k.id)")
}
