package search

import (
	"findaso/internal/apple"
	"findaso/internal/catalog"
	"reflect"
	"testing"
)

func TestBrazilExpansion(t *testing.T) {
	d := Discovery{91, "BR", "pt-BR", 0}
	desc := "Você pode falar com um terapeuta de IA por texto. Ansiedade e autoestima. Como funciona. Não substitui."
	peers := []peer{{"psicólogo", "Terapia online: Uno Psicólogo e", "Saúde mental", "10", 11}, {"terapeuta", "Terapia online: Dois Psicólogo e", "Saúde mental", "10", 12}}
	run := func() map[string]candidate {
		m := map[string]candidate{}
		for _, c := range d.expand("Psicólogo online: Demo", desc, nil, peers) {
			if _, ok := m[c.Term]; ok || c.DiscoveryScore > 100 || len(c.Sources) == 0 {
				t.Fatal(c)
			}
			m[c.Term] = c
		}
		return m
	}
	if run()["saúde mental"].Term != "" || run()["terapia virtual"].Term != "" {
		t.Fatal("same developer")
	}
	peers[1].Developer = "20"
	got := run()
	if !reflect.DeepEqual(got, run()) {
		t.Fatal("unstable results")
	}
	for _, term := range []string{"ansiedade", "autoestima", "terapeuta de ia", "psicóloga online", "psicologo online", "psicólogo por chat", "terapia com ia", "saúde mental"} {
		if got[term].Term == "" {
			t.Error(term)
		}
	}
	for _, term := range []string{"você", "uma", "que", "como funciona", "não substitui", "psicólogo e", "uno", "dois"} {
		if got[term].Term != "" {
			t.Error(term)
		}
	}
	if len(d.expand("Weather", "Weather", nil, nil)) != 1 {
		t.Fatal("unrelated expansion")
	}
}

func TestCandidatePlanArchive(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	d := Discovery{91, "BR", "pt-BR", 2}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	id := trackedSearch(t, s, apple.Query{Term: "psicólogo online", Country: "BR", Locale: "pt-BR"}, 1, `{"resultCount":2,"results":[{"trackId":91,"kind":"software","trackName":"Demo"},{"trackId":92,"kind":"software","trackName":"Psicólogo","artistId":5}]}`)
	_, err = s.pool.Exec(ctx, "INSERT INTO app_discovery_searches(track_id,run_id,reason) VALUES(91,$1,'title')", id)
	check(t, err)
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	check(t, s.Schedule(ctx))
	completeDiscoveryLookup(t, s, 1, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"Demo: Psicólogo online","description":"Terapeuta de IA por texto. Ansiedade."}]}`)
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
