package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAdsCLI(t *testing.T) {
	var out bytes.Buffer
	const month = "2025-01"
	args := []string{"--month", month, "--country", "USA", "--term", "PDF Scanner"}
	if err := adsCommand(t.Context(), nil, nil, append([]string{"preview"}, args...), nil, &out); err != nil || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), `"pageSize": 5`) || !strings.Contains(out.String(), `"value": "pdf scanner"`) {
		t.Fatal(err, out.String())
	}
	q, id, err := adsOptions("popularity", append(args, "--account", "123"))
	if err != nil || id != 123 || q.Country != "US" || q.Term != "pdf scanner" {
		t.Fatal(err, q, id)
	}
	q, id, err = adsOptions("popularity", append(args, "--account", "0123", "--offset", "010", "--limit", "010"))
	if err != nil || id != 123 || q.Offset != 10 || q.Limit != 10 {
		t.Fatal(q, id, err)
	}
	for _, filter := range []string{"--term", "--genre"} {
		if _, _, err := adsOptions("preview", append(args, filter, "")); err == nil {
			t.Fatal(filter)
		}
	}
	for _, cmd := range []string{"import-astro BR 2026-01-01", "popularity", "list extra", "results -1", "replay 1 2", "bogus", "preview --account 1", "popularity --token secret-marker"} {
		if err := adsCommand(t.Context(), nil, nil, strings.Fields(cmd), nil, &out); err == nil || strings.Contains(err.Error(), "secret-marker") {
			t.Fatal(cmd, err)
		}
	}
	for _, s := range []string{"", "\n", strings.Repeat("x", 16385)} {
		if _, err := adsToken(strings.NewReader(s)); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
	if v, err := adsToken(strings.NewReader("example\n")); err != nil || v != "example" {
		t.Fatal("pipe failed")
	}
}

func TestAdsKeywordsCLI(t *testing.T) {
	o, err := keywordFlags([]string{"--app", "042", "--country", "bra", "--term", "Galeria  Online", "--term", "aquarelas", "--term", "galeria online"})
	if err != nil || o.query.App != 42 || o.query.Country != "BR" || o.watched || strings.Join(o.query.Terms, "|") != "galeria online|aquarelas" {
		t.Fatal(o, err)
	}
	o, err = keywordFlags([]string{"--app", "42", "--country", "TR", "--watched", "--max-age", "0", "--batches", "20"})
	if err != nil || !o.watched || o.maxAge != 0 || o.batches != 20 || len(o.query.Terms) != 0 {
		t.Fatal(o, err)
	}
	many := []string{"--app", "1", "--country", "US"}
	for i := range 101 {
		many = append(many, "--term", strings.Repeat("x", i+1))
	}
	for _, bad := range [][]string{
		{}, {"--app", "42", "--country", "BR"}, {"--app", "42", "--country", "BR", "--watched", "--term", "a"},
		{"--country", "BR", "--watched"}, {"--app", "0", "--country", "BR", "--watched"}, {"--app", "-1", "--country", "BR", "--watched"},
		{"--app", "42", "--watched"}, {"--app", "42", "--country", "ZZ", "--watched"}, {"--app", "42", "--country", "BR", "--term", " "},
		{"--app", "42", "--country", "BR", "--watched", "--batches", "0"}, {"--app", "42", "--country", "BR", "--watched", "--batches", "21"},
		{"--app", "42", "--country", "BR", "--watched", "--max-age", "-1h"}, {"--app", "42", "--country", "BR", "--watched", "extra"},
		{"--app", "42", "--country", "BR", "--watched", "--cookie", "secret-marker"}, many,
		{"--app", "42", "--country", "BR", "--term", "a", "--batches", "2"}, {"--app", "42", "--country", "BR", "--term", "a", "--max-age", "1h"},
	} {
		if _, err := keywordFlags(bad); err == nil || strings.Contains(err.Error(), "secret-marker") {
			t.Fatal(bad, err)
		}
	}
	var out bytes.Buffer
	valid := []string{"--app", "42", "--country", "BR", "--term", "aquarelas"}
	for _, stdin := range []string{"", "\n", "no-pairs", "a=b\r\nHost: evil", strings.Repeat("a=b; ", 7000)} {
		if err := adsKeywords(t.Context(), nil, nil, nil, valid, strings.NewReader(stdin), &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted cookie input", len(stdin), err)
		}
	}
	none := func(context.Context, string, time.Duration, int) ([]string, error) { return nil, nil }
	watched := []string{"--app", "42", "--country", "BR", "--watched"}
	if err := adsKeywords(t.Context(), nil, nil, none, watched, strings.NewReader("a=b\n"), &out); err != nil ||
		!json.Valid(out.Bytes()) || !strings.Contains(out.String(), `"requested": 0`) {
		t.Fatal(err, out.String())
	}
}
