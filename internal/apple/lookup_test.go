package apple

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestLookupQuery(t *testing.T) {
	q := LookupQuery{IDs: []int64{9007199254740993, 2, 2}, Country: "aut", Locale: "en-GB"}
	resolved, err := q.Resolve()
	if err != nil || resolved.Country != "AT" || resolved.Locale != "en-GB" || resolved.Language != "en_gb" ||
		!slices.Equal(resolved.IDs, []int64{2, 9007199254740993}) {
		t.Fatal(resolved, err)
	}
	const expected = "https://itunes.apple.com/lookup?country=AT&id=2%2C9007199254740993&lang=en_gb"
	if q.URL() != expected || resolved.URL() != expected || !slices.Equal(q.IDs, []int64{9007199254740993, 2, 2}) {
		t.Fatal("unstable lookup", q, q.URL(), resolved.URL())
	}
	batch := LookupQuery{IDs: make([]int64, LookupBatchSize), Country: "TR"}
	for i := range batch.IDs {
		batch.IDs[i] = int64(i + 1)
	}
	resolved, err = batch.Resolve()
	if err != nil || len(resolved.IDs) != LookupBatchSize || resolved.Locale != "en-GB" || resolved.Language != "en_gb" {
		t.Fatal(resolved, err)
	}
}

func TestInvalidLookupNeverFetches(t *testing.T) {
	client := &Client{transport: testTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid query reached transport")
		return nil, nil
	})}
	oversized := make([]int64, LookupBatchSize+1)
	for i := range oversized {
		oversized[i] = int64(i + 1)
	}
	for _, q := range []LookupQuery{
		{Country: "US"},
		{Country: "US", IDs: []int64{1, 0}},
		{Country: "US", IDs: []int64{-1}},
		{Country: "US", IDs: oversized},
		{Country: "ZZ", IDs: []int64{1}},
		{Country: "AT", Locale: "de-AT", IDs: []int64{1}},
		{Country: "AT", Locale: "de-DE", Language: "en_gb", IDs: []int64{1}},
	} {
		if _, err := client.Lookup(t.Context(), q); err == nil || q.URL() != "" {
			t.Errorf("accepted invalid query %+v", q)
		}
	}
}

func TestLookupRetainsRawResponse(t *testing.T) {
	const body = "\n before parsing \x00 "
	for _, status := range []int{200, 302, 429, 503} {
		client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.String() != "/lookup?country=TR&id=1%2C9&lang=tr_tr" ||
				r.Header.Get("Accept-Encoding") != "identity" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			}
			w.Header().Set("Location", "/redirect")
			w.Header().Set("Content-Language", "tr")
			w.Header().Set("Retry-After", "90")
			w.Header().Set("Cache-Control", "max-age=7200")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		})
		q := LookupQuery{Country: "TR", Locale: "tr", IDs: []int64{9, 1}}
		res, err := client.Lookup(t.Context(), q)
		if err != nil || res.Status != status || string(res.Body) != body ||
			res.RetryAfter != 90*time.Second || res.RetryAfterHeader != "90" || res.ContentLanguage != "tr" ||
			res.CacheControl != "max-age=7200" || res.FreshUntil == nil || time.Until(*res.FreshUntil) < time.Hour {
			t.Fatal(res, err)
		}
	}
}

func TestLookupTimeout(t *testing.T) {
	client := localClient(t, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := client.Lookup(ctx, LookupQuery{Country: "US", IDs: []int64{42}})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected lookup timeout, got %v", err)
	}
}

func TestParseLookupPartialUnorderedAndEmpty(t *testing.T) {
	const first = `{"trackId":9007199254740993, "trackName":"Yazı", "kind":"software","wrapperType":"software","futureField":[null,{},0]}`
	ids := []int64{1, 2, 9007199254740993}
	rows, err := ParseLookup([]byte(`{"resultCount":2,"results":[`+first+`,{"trackId":1,"wrapperType":"software"}]}`), ids)
	if err != nil || len(rows) != 2 || rows[0].TrackID != ids[2] || rows[0].Name != "Yazı" ||
		string(rows[0].Raw) != first || rows[1].TrackID != 1 {
		t.Fatal(rows, err)
	}
	rows, err = ParseLookup([]byte(`{"resultCount":0,"results":[]}`), ids)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestParseLookupRejectsInvalidResponses(t *testing.T) {
	for _, input := range []string{
		"", "{", `{}`, `{"resultCount":0,"results":null}`,
		`{"resultCount":2,"results":[{"trackId":1,"kind":"software"}]}`,
		`{"resultCount":1,"results":[{"trackId":3,"kind":"software"}]}`,
		`{"resultCount":2,"results":[{"trackId":1,"kind":"software"},{"trackId":1,"kind":"software"}]}`,
		`{"resultCount":2,"results":[{"trackId":1,"kind":"software"},{"trackId":3,"kind":"software"}]}`,
		`{"resultCount":1,"results":[{"trackId":1,"kind":"song"}]}`,
		`{"resultCount":1,"results":[{"trackId":1,"kind":"software","wrapperType":"track"}]}`,
		`{"resultCount":1,"results":[{"trackId":1,"kind":"movie","wrapperType":"software"}]}`,
		`{"resultCount":1,"results":[{"trackId":1,"kind":true}]}`,
		`{"resultCount":1,"results":[{"trackId":1}]}`,
		`{"resultCount":1,"results":[{"trackId":-1,"kind":"software"}]}`,
	} {
		if rows, err := ParseLookup([]byte(input), []int64{1, 2}); err == nil || rows != nil {
			t.Errorf("accepted invalid lookup %q: %v, %v", input, rows, err)
		}
	}
}
