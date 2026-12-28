package apple

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPopularityQuery(t *testing.T) {
	q := PopularityQuery{Country: "usa", Month: "2024-02", Genre: "productivity_utilities",
		Term: "a & b", Offset: 25, Limit: 5000}
	got, err := q.Resolve()
	if err != nil || got.Country != "US" || got.Genre != "PRODUCTIVITY_UTILITIES" || got.Term != q.Term {
		t.Fatal(got, err)
	}
	body, err := q.Body()
	if err != nil {
		t.Fatal(err)
	}
	var actual, expected any
	const want = `{
		"filters":[
			{"field":"countryOrRegion","operator":"EQUALS","value":"US"},
			{"field":"genre","operator":"EQUALS","value":"PRODUCTIVITY_UTILITIES"},
			{"field":"searchTerm","operator":"EQUALS","value":"a & b"}
		],
		"timeRange":{"start":"2024-02-01","end":"2024-02-29","timeZone":"UTC","granularity":"MONTHLY"},
		"pagination":{"offset":25,"pageSize":5000}
	}`
	if json.Unmarshal(body, &actual) != nil || json.Unmarshal([]byte(want), &expected) != nil ||
		!reflect.DeepEqual(actual, expected) {
		t.Fatalf("unexpected popularity query %s", body)
	}
	q = PopularityQuery{Country: "uk", Month: "2024-12", Limit: 1}
	body, err = q.Body()
	if err != nil || !strings.Contains(string(body), `"value":"GB"`) ||
		!strings.Contains(string(body), `"end":"2024-12-31"`) || strings.Count(string(body), `"operator"`) != 1 {
		t.Fatal(string(body), err)
	}
}

func TestPopularityRejectInvalidQueries(t *testing.T) {
	for _, change := range []func(*PopularityQuery){
		func(q *PopularityQuery) { q.Country = "ZZ" },
		func(q *PopularityQuery) { q.Month = "2020-2" },
		func(q *PopularityQuery) { q.Month = "2020-13" },
		func(q *PopularityQuery) { q.Month = "0000-01" },
		func(q *PopularityQuery) { q.Month = time.Now().UTC().Format("2006-01") },
		func(q *PopularityQuery) { q.Month = "9999-12" },
		func(q *PopularityQuery) { q.Genre = "travel,games" },
		func(q *PopularityQuery) { q.Genre = "   " },
		func(q *PopularityQuery) { q.Term = "   " },
		func(q *PopularityQuery) { q.Term = "bad\x00term" },
		func(q *PopularityQuery) { q.Term = "\xff" },
		func(q *PopularityQuery) { q.Term = strings.Repeat("a", 1025) },
		func(q *PopularityQuery) { q.Limit = 0 },
		func(q *PopularityQuery) { q.Limit = 5001 },
		func(q *PopularityQuery) { q.Offset = -1 },
	} {
		q := PopularityQuery{Country: "TR", Month: "2020-01", Limit: 1}
		change(&q)
		if b, err := q.Body(); err == nil || b != nil {
			t.Fatalf("accepted invalid query %+v", q)
		}
	}
}

func TestParsePopularity(t *testing.T) {
	q := PopularityQuery{Country: "aut", Month: "2024-02", Limit: 2, Offset: 4}
	body := `{"result":{"rows":[
		{"countryOrRegion":"AT","month":"2024-02","genre":"TRAVEL","searchTerm":"Flüge",
		 "rankInGenre":75,"searchPopularityInGenre":100,"searchPopularity1to100":1,"searchPopularity1to5":5},
		{"countryOrRegion":"AT","month":"2024-02","genre":"GAMES","searchTerm":"spiele",
		 "rankInGenre":null,"extra":{"future":true}}]},
		"error":null,"pagination":{"offset":4,"pageSize":2,"totalCount":6}}`
	page, err := ParsePopularity([]byte(body), q)
	if err != nil || len(page.Rows) != 2 || page.TotalCount == nil || *page.TotalCount != 6 {
		t.Fatal(page, err)
	}
	a, b := page.Rows[0], page.Rows[1]
	if a.Term != "flüge" || a.Rank == nil || *a.Rank != 75 || a.GenreScore == nil || *a.GenreScore != 100 ||
		a.Score == nil || *a.Score != 1 || a.Tier == nil || *a.Tier != 5 ||
		b.Genre != "GAMES" || b.Rank != nil || b.GenreScore != nil || b.Score != nil || b.Tier != nil {
		t.Fatal(a, b)
	}
	page, err = ParsePopularity([]byte(`{"result":{"rows":[]}}`), q)
	if err != nil || page.Rows == nil || len(page.Rows) != 0 || page.TotalCount != nil {
		t.Fatal(page, err)
	}
}

func TestPopularityLowercaseScope(t *testing.T) {
	q := PopularityQuery{Country: "tur", Month: "2024-10", Term: "İLAÇ TAKİBİ IŞIK", Limit: 1}
	body, err := q.Body()
	if err != nil || !strings.Contains(string(body), `"value":"ilaç takibi ışık"`) {
		t.Fatal(string(body), err)
	}
	const raw = `{"result":{"rows":[{"countryOrRegion":"TR","month":"2024-10","genre":"TRAVEL","searchTerm":"İlaç Takibi Işık"}]}}`
	page, err := ParsePopularity([]byte(raw), q)
	if err != nil || len(page.Rows) != 1 || page.Rows[0].Term != "ilaç takibi ışık" {
		t.Fatal(page, err)
	}
	for _, other := range []string{"ilaç takibi işik", "ilac takibi ışık", "ilaç  takibi ışık"} {
		if _, err := ParsePopularity([]byte(strings.Replace(raw, "İlaç Takibi Işık", other, 1)), q); err == nil {
			t.Fatalf("accepted unrelated report term %q", other)
		}
	}
	q.Country, q.Term = "US", strings.Repeat("İ", 512)
	if _, err := q.Body(); err == nil {
		t.Fatal("accepted a lowercase filter exceeding the byte limit")
	}
}

func TestParsePopularityRejectsBadPages(t *testing.T) {
	q := PopularityQuery{Country: "US", Month: "2024-10", Genre: "TRAVEL", Term: "flights", Limit: 1}
	const row = `{"countryOrRegion":"US","month":"2024-10","genre":"TRAVEL","searchTerm":"flights"}`
	const good = `{"result":{"rows":[` + row + `]}}`
	if _, err := ParsePopularity([]byte(good), q); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{
		"", "null", "{", "{}", good + "{}", `{"result":{}}`, `{"result":{"rows":null}}`,
		`{"result":{"rows":[null]}}`, `{"result":{"rows":{}}}`, `{"result":{"rows":[` + row + "," + row + `]}}`,
		`{"error":{"message":"sensitive"},"result":{"rows":[]}}`,
		`{"pagination":{"offset":1},"result":{"rows":[]}}`,
		`{"pagination":{"pageSize":2},"result":{"rows":[]}}`,
		`{"pagination":{"totalCount":-1},"result":{"rows":[]}}`,
		`{"pagination":{"totalCount":3},"result":{"rows":[]}}`,
		strings.Replace(good, "{", `{"pagination":{"totalCount":0},`, 1),
		strings.Replace(good, "US", "GB", 1), strings.Replace(good, "2024-10", "2024-11", 1),
		strings.Replace(good, "TRAVEL", "GAMES", 1), strings.Replace(good, "flights", "sensitive", 1),
		strings.Replace(good, "flights", "\xff", 1),
	} {
		if p, err := ParsePopularity([]byte(input), q); err == nil || p.Rows != nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("invalid result accepted or echoed: %v, %v", p, err)
		}
	}
	for _, metric := range []string{
		`"rankInGenre":0`, `"rankInGenre":2147483648`, `"searchPopularityInGenre":-1`,
		`"searchPopularityInGenre":101`, `"searchPopularity1to100":0`, `"searchPopularity1to100":101`,
		`"searchPopularity1to5":6`, `"searchPopularity1to5":0`, `"searchPopularity1to5":"sensitive"`,
	} {
		bad := strings.Replace(good, `"countryOrRegion"`, metric+`,"countryOrRegion"`, 1)
		if p, err := ParsePopularity([]byte(bad), q); err == nil || p.Rows != nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatal(metric, p, err)
		}
	}
}
