package search

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func loopSource(text string) LoopInput {
	return LoopInput{Country: "BR", Locale: "pt-BR", Apps: []LoopApp{{ID: 10, Title: text}}}
}

func loopBuild(t testing.TB, src LoopInput) *LoopGenerator {
	t.Helper()
	g, err := NewLoopGenerator(src)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func loopStep(t testing.TB, g *LoopGenerator, token string, limit, steps int) LoopBatch {
	t.Helper()
	b, err := g.Next(t.Context(), token, limit, steps, time.Second)
	if err != nil || len(b.Candidates) > limit || b.Inspected > steps || !b.Done && (b.Cursor == "" || b.Cursor == token) {
		t.Fatalf("invalid step: %v %+v", err, b)
	}
	return b
}

func loopCollect(t *testing.T, src LoopInput, limit, steps int) []LoopCandidate {
	t.Helper()
	g := loopBuild(t, src)
	var token string
	var all []LoopCandidate
	seen := map[string]bool{}
	for i := 0; i < 20000; i++ {
		b := loopStep(t, g, token, limit, steps)
		for _, c := range b.Candidates {
			if seen[c.Term] || utf8.RuneCountInString(c.Term) > 30 {
				t.Fatalf("duplicate or long: %+v", c)
			}
			seen[c.Term] = true
			all = append(all, c)
		}
		if b.Done {
			return all
		}
		token = b.Cursor
	}
	t.Fatal("generator did not terminate")
	return nil
}

// Independent finite oracle. Enumerate every string, then remove descendants
// of zero terms using padded full-word matching, without prefix pruning.
func TestLoopExhaustive(t *testing.T) {
	words := []string{"calma", "mente", "saúde"}
	for _, tc := range []struct {
		zeros []string
		want  int
	}{{nil, 363}, {words, 3}, {[]string{"saúde", "calma mente"}, 22}, {[]string{"mente calma"}, 0}, {[]string{"mente mente"}, 0}} {
		in := loopSource(strings.Join(words, ". "))
		in.Zeros = tc.zeros
		var want []string
		layer := []string{""}
		for n := 1; n <= 5; n++ {
			var next []string
			for _, prefix := range layer {
				for _, w := range words {
					term := strings.TrimSpace(prefix + " " + w)
					next = append(next, term)
					blocked := false
					for _, z := range tc.zeros {
						if term != z && strings.Contains(" "+term+" ", " "+z+" ") {
							blocked = true
						}
					}
					if !blocked {
						want = append(want, term)
					}
				}
			}
			layer = next
		}
		got := loopCollect(t, in, 7, 11)
		if tc.want != 0 && len(got) != tc.want || len(got) != len(want) {
			t.Fatalf("zeros %v: %d != %d", tc.zeros, len(got), len(want))
		}
		for i, c := range got {
			if c.Term != want[i] || c.Zero != slices.Contains(tc.zeros, c.Term) {
				t.Fatalf("%d got %+v want %s", i, c, want[i])
			}
		}
		if !reflect.DeepEqual(got, loopCollect(t, in, 500, 5000)) {
			t.Fatal("results depend on budget")
		}
	}
}

func TestLoopPrioritySupportAndBoundaries(t *testing.T) {
	in := LoopInput{Country: "BR", Apps: []LoopApp{
		{ID: 4, Title: "amarelo amarelo. branco", Subtitle: "branco laranja", Description: "laranja amarelo"},
		{ID: 1, Title: "branco amarelo", Subtitle: "laranja branco", Description: "branco amarelo"},
		{ID: 8, Title: "vermelho", Subtitle: "laranja branco", Description: "branco laranja"},
		{ID: 2, Title: "laranja", Subtitle: "cinzento", Description: "cinzento"},
	}}
	in.Scores = map[string]int{"amarelo branco": 5, "cinzento laranja": 95}
	got := loopCollect(t, in, 2, 3)
	byTerm := map[string]LoopCandidate{}
	var doubles []string
	for _, c := range got {
		byTerm[c.Term] = c
		if len(c.Words) == 2 {
			doubles = append(doubles, c.Term)
		}
	}
	if c := byTerm["amarelo"]; c.Support != 2 || len(c.Origins) != 5 || !slices.Equal(c.Apps, []int64{1, 4}) {
		t.Fatal(c)
	}
	if !slices.Equal(doubles[:5], []string{"amarelo amarelo", "branco amarelo", "laranja branco", "branco laranja", "laranja amarelo"}) {
		t.Fatal(doubles)
	}
	if byTerm["laranja branco"].Support != 2 || byTerm["branco laranja"].Support != 1 {
		t.Fatal(doubles)
	}
	if _, ok := byTerm["amarelo vermelho"]; ok {
		t.Fatal("mixed apps")
	}
	if c := byTerm["amarelo branco"]; c.Source != "combination" || c.Support != 2 || c.Score == nil || *c.Score != 5 {
		t.Fatal(c)
	}
	if c := byTerm["laranja cinzento"]; c.Source != "combination" || c.Support != 1 {
		t.Fatal(c)
	}
	if slices.Index(doubles, "branco branco") > slices.Index(doubles, "cinzento laranja") || slices.Index(doubles, "cinzento laranja") > slices.Index(doubles, "laranja cinzento") {
		t.Fatal(doubles)
	}
	slices.Reverse(in.Apps)
	if !reflect.DeepEqual(got, loopCollect(t, in, 500, 5000)) {
		t.Fatal("unstable app ordering")
	}
}

func TestLoopLanguageAndCounts(t *testing.T) {
	for _, tc := range []struct{ country, locale, text, a, b, sep string }{
		{"TR", "tr", "IŞIK İZLE", "ışık", "izle", " "},
		{"BR", "pt-BR", "SAU\u0301DE   mental", "saúde", "mental", " "},
		{"JP", "ja", "睡眠記録", "睡眠", "記録", ""},
		{"CN", "zh-Hans", "睡眠记录", "睡眠", "记录", ""},
		{"TW", "zh-Hant", "睡眠記錄", "睡眠", "記錄", ""},
		{"TH", "th", "บันทึกสุขภาพ", "บันทึก", "สุขภาพ", ""},
		{"JP", "ja", "AI睡眠", "ai", "睡眠", ""},
		{"JP", "ja", "PDF Viewer", "pdf", "viewer", " "},
	} {
		in := loopSource(tc.text)
		in.Country, in.Locale = tc.country, tc.locale
		g := loopBuild(t, in)
		b := loopStep(t, g, "", 6, 100)
		var terms []string
		for _, item := range b.Candidates {
			terms = append(terms, item.Term)
		}
		if b.Vocabulary != 2 || len(terms) != 6 || terms[2] != tc.a+tc.sep+tc.b || !slices.Contains(terms, tc.b+tc.sep+tc.a) {
			t.Fatal(tc.locale, terms)
		}
	}
	word := strings.Repeat("ç", 14)
	in := loopSource(word + " " + word + "a. " + strings.Repeat("ü", 31))
	got := loopCollect(t, in, 20, 200)
	if len(got) != 5 || got[2].Term != word+" "+word+"a" || utf8.RuneCountInString(got[2].Term) != 30 {
		t.Fatal(got)
	}
	long := loopCollect(t, loopSource("x"), 1, 5)
	if len(long) != 14 || long[0].Term != "x x" || strings.Count(long[13].Term, "x") != 15 {
		t.Fatal(long)
	}
	if got := loopCollect(t, loopSource(" \n— ."), 1, 5); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestLoopScoreIsNotZeroEvidence(t *testing.T) {
	in := loopSource("unidas aluguel de carros")
	in.Scores = map[string]int{"unidas": 5, "unidas aluguel": 5, "unidas aluguel de": 5, "unidas aluguel de carros": 61}
	g := loopBuild(t, in)
	b := loopStep(t, g, "", 100, 5000)
	for _, c := range b.Candidates {
		if c.Term == "unidas aluguel de carros" && c.Score != nil && *c.Score == 61 && !c.Zero && c.Source == "title" {
			return
		}
	}
	t.Fatal("lost extension of 5-point prefix")
}

func TestLoopSnapshotAndLimits(t *testing.T) {
	in := loopSource("calma mente saúde")
	g := loopBuild(t, in)
	b := loopStep(t, g, "", 5, 500)
	saved := loopStep(t, g, b.Cursor, 10, 500)
	if !reflect.DeepEqual(saved, loopStep(t, loopBuild(t, in), b.Cursor, 10, 500)) {
		t.Fatal("restart changed output")
	}
	for _, bad := range []string{"not a cursor", strings.Repeat("x", 1050), b.Cursor + "1"} {
		if _, err := g.Next(t.Context(), bad, 1, 1, time.Second); err == nil {
			t.Fatal("bad cursor accepted")
		}
	}
	in.Zeros = []string{"mente"}
	if _, err := loopBuild(t, in).Next(t.Context(), b.Cursor, 1, 1, time.Second); err == nil {
		t.Fatal("changed data accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := g.Next(ctx, "", 1, 1, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, bad := range []LoopInput{
		{}, {Country: "XR", Apps: in.Apps}, {Country: "BR", Locale: "ja", Apps: in.Apps},
		{Country: "BR", Apps: []LoopApp{{ID: 2}, {ID: 2}}},
		{Country: "BR", Apps: in.Apps, Scores: map[string]int{"a": 101}},
		{Country: "BR", Apps: in.Apps, Scores: map[string]int{"A": 10, "a": 5}},
		loopSource("bad\xff"),
	} {
		if _, err := NewLoopGenerator(bad); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}

func loopHundred() LoopInput {
	var terms []string
	for i := 0; i < 100; i++ {
		terms = append(terms, fmt.Sprintf("word%05d", i))
	}
	return loopSource(strings.Join(terms, ". "))
}

func TestLoopMillionResume(t *testing.T) {
	in := loopHundred()
	g := loopBuild(t, in)
	// 100 singles + 10,000 pairs precede the 1,000,000 triples.
	var cursor string
	first := loopStep(t, g, "", 100, 5000)
	second := loopStep(t, g, first.Cursor, 100, 5000)
	if !reflect.DeepEqual(second, loopStep(t, loopBuild(t, in), first.Cursor, 100, 5000)) || len(second.Candidates) != 100 {
		t.Fatal("first resume failed")
	}
	for i := 0; i < 102; i++ {
		b := loopStep(t, g, cursor, 100, 5000)
		if len(b.Candidates) != 100 || b.Done {
			t.Fatal(i, len(b.Candidates))
		}
		cursor = b.Cursor
	}
	next := loopStep(t, g, cursor, 100, 5000)
	again := loopStep(t, loopBuild(t, in), cursor, 100, 5000)
	if !reflect.DeepEqual(next, again) || len(next.Candidates) != 100 || next.Candidates[0].Term != "word00000 word00001 word00000" {
		t.Fatal("million-case cursor mismatch")
	}
	t.Logf("second triple batch: %d inspected, %d cursor bytes", again.Inspected, len(again.Cursor))
}

func TestLoopManyDeadBranches(t *testing.T) {
	in := loopHundred()
	in.Apps = nil
	for i := range 100 {
		// Two apps per word avoid the single-app jump optimization.
		for j := range 2 {
			in.Apps = append(in.Apps, LoopApp{ID: int64(2*i + j + 1), Title: fmt.Sprintf("word%05d", i)})
		}
	}
	g := loopBuild(t, in)
	b := loopStep(t, g, "", 100, 5000)
	next := loopStep(t, g, b.Cursor, 500, 5000)
	if next.Inspected != 5000 || next.Disjoint < 4800 || next.Done || len(next.Candidates) > 50 {
		t.Fatal(next.Inspected, next.Disjoint, len(next.Candidates))
	}
}

func TestLoopScoreTierUsesNormalizedKey(t *testing.T) {
	in := loopSource("calma. mente")
	in.Scores = map[string]int{strings.Repeat(" ", 31) + "CALMA  mente": 61, "calma": 5, "mente": 40}
	got := loopCollect(t, in, 2, 7)
	if got[0].Term != "calma" || got[1].Term != "mente" || got[2].Term != "calma mente" || got[2].Score == nil || *got[2].Score != 61 || got[5].Term != "calma calma" {
		t.Fatal(got[:6])
	}
}

func TestLoopDenseSplitsAcrossRestarts(t *testing.T) {
	in := loopSource("睡眠。睡。眠")
	in.Country, in.Locale = "CN", "zh-Hans"
	for _, zeros := range [][]string{nil, {"睡"}} {
		in.Zeros = zeros
		seen := map[string]bool{}
		var token string
		for range 120 {
			b := loopStep(t, loopBuild(t, in), token, 3, 7)
			for _, c := range b.Candidates {
				if seen[c.Term] {
					t.Fatalf("duplicate %q with zeros %v", c.Term, zeros)
				}
				seen[c.Term] = true
			}
			if b.Done || len(seen) > 30 {
				break
			}
			token = b.Cursor
		}
		if !seen["睡眠"] || !seen["睡眠睡眠"] || seen["睡睡"] != (len(zeros) == 0) {
			t.Fatal(zeros, seen)
		}
	}
}

func TestLoopSupportAgainstAppProducts(t *testing.T) {
	// Independently enumerate the small per-app products. Supports jump
	// between distinct levels and intersection can exclude an interior ID.
	in := LoopInput{Country: "BR", Scores: map[string]int{"absolute": 5, "absolute absolute": 67, "calendar absolute": 5}}
	want := map[string][]int64{}
	for i, vocab := range []string{"absolute calendar newwords", "absolute features", "calendar features", "absolute calendar", "absolute calendar features", "absolute newwords"} {
		id := int64(i + 1)
		words := strings.Fields(vocab)
		in.Apps = append(in.Apps, LoopApp{ID: id, Title: strings.Join(words, ". ")})
		layer := []string{""}
		for depth := 1; depth <= 3; depth++ {
			var next []string
			for _, prev := range layer {
				for _, w := range words {
					term := strings.TrimSpace(prev + " " + w)
					want[term] = append(want[term], id)
					next = append(next, term)
				}
			}
			layer = next
		}
	}
	var last LoopCandidate
	for _, c := range loopCollect(t, in, 1, 2) {
		if !slices.Equal(c.Apps, want[c.Term]) || c.Support != len(want[c.Term]) ||
			len(c.Words) == len(last.Words) && c.Support > last.Support {
			t.Fatal(c, last, want[c.Term])
		}
		delete(want, c.Term)
		last = c
	}
	if len(want) > 0 {
		t.Fatal(want)
	}
}

func TestLoopSharedDenseSpelling(t *testing.T) {
	for _, sep := range []string{" ", "。"} {
		in := LoopInput{Country: "CN", Locale: "zh-Hans", Apps: []LoopApp{
			{ID: 1, Title: strings.Join([]string{"睡", "眠", "记录"}, sep)},
			{ID: 2, Title: strings.Join([]string{"睡眠", "记", "录"}, sep)},
		}}
		g := loopBuild(t, in)
		b := loopStep(t, g, "", 120, 5000)
		n := 0
		for _, c := range b.Candidates {
			if c.Term != "睡眠记录" {
				continue
			}
			n++
			if !slices.Equal(c.Apps, []int64{1, 2}) || sep == " " && (len(c.Origins) != 2 || c.Support != 2) {
				t.Fatal(c)
			}
		}
		if n != 1 {
			t.Fatalf("expected one query, got %d", n)
		}
	}
}

func TestLoopSparseSkip(t *testing.T) {
	in := loopFixture("disjoint")
	g := loopBuild(t, in)
	b := loopStep(t, g, "", 500, 5000)
	if !b.Done || len(b.Candidates) != 300 || b.Inspected > 1000 || b.Disjoint < 29000 {
		t.Fatal(b.Done, len(b.Candidates), b.Inspected, b.Disjoint)
	}
	if !reflect.DeepEqual(b.Candidates, loopCollect(t, in, 3, 1)) {
		t.Fatal("changed sparse order")
	}
}
