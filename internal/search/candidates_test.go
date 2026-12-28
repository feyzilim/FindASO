package search

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"findaso/internal/apple"
)

func TestCandidatesUseOnlySelectedTitle(t *testing.T) {
	low, high := 35, 85
	terms := []popularityTerm{
		{"bike routes", &high, "TRAVEL", 5, "2025-02"},
		{"scanner", &high, "BUSINESS", 5, "2025-02"},
		{"pdf scanner", &low, "BUSINESS", 5, "2025-02"},
		{"PDF Scanner", &high, "BUSINESS", 1, "2025-01"}, // Earlier observation.
		{"pdf reader", &high, "BUSINESS", 1, "2025-01"},
	}
	want := []candidate{
		{Term: "pdf scanner", Reason: "title_ads", Score: &low, Genre: "BUSINESS", AdsRunID: 5, AdsMonth: "2025-02"},
		{Term: "scanner", Reason: "title_ads", Score: &high, Genre: "BUSINESS", AdsRunID: 5, AdsMonth: "2025-02"},
		{Term: "pdf reader", Reason: "related_ads", Score: &high, Genre: "BUSINESS", AdsRunID: 1, AdsMonth: "2025-01"},
		{Term: "pdf", Reason: "title"},
	}
	if got := (Discovery{}).candidates("PDF Scanner Pro", "", terms); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	// A second request in the same market starts with its own title only.
	got := (Discovery{}).candidates("Bike Routes", "", terms)
	if len(got) != 3 || got[0].Term != "bike routes" || got[1].Term != "bike" || got[2].Term != "routes" {
		t.Fatal(got)
	}
}

func TestCandidatesRequireUsefulWholeWords(t *testing.T) {
	high, low := 92, 54
	terms := []popularityTerm{
		{Term: "ai music", Score: &high}, {Term: "dating app", Score: &high},
		{Term: "translators guide", Score: &high}, {Term: "translator\nkeyboard", Score: &high},
		{"voice translator", &low, "TRAVEL", 11, "2025-01"}, {"text translator", &high, "TRAVEL", 11, "2025-01"},
	}
	got := (Discovery{}).candidates("AI Translator: Text App", "", terms)
	var related []string
	for _, c := range got {
		switch c.Reason {
		case "related_ads":
			if c.AdsRunID != 11 || c.AdsMonth != "2025-01" {
				t.Fatal(c)
			}
			related = append(related, c.Term)
		case "title":
			if c.Score != nil || c.AdsRunID != 0 || c.AdsMonth != "" || strings.Contains(c.Term, "translator text") {
				t.Fatal(c)
			}
		default:
			t.Fatal(c)
		}
	}
	if !slices.Equal(related, []string{"text translator", "voice translator"}) {
		t.Fatal(got)
	}
}

func TestCandidatesWithoutAds(t *testing.T) {
	got := (Discovery{}).candidates("Café Notları: Cafe\u0301 Notları", "", nil)
	if len(got) != 3 || got[0].Term != "café notları" {
		t.Fatal(got)
	}
	for _, c := range got {
		if c.Score != nil || c.Reason != "title" || (apple.Query{Country: "TR", Term: c.Term}).Validate() != nil {
			t.Fatal(c)
		}
	}
	if got = (Discovery{}).candidates("辞書", "", nil); len(got) != 1 || got[0].Term != "辞書" {
		t.Fatal(got)
	}
}

func TestNoDiscoveryFromInvalidOrMissingTitle(t *testing.T) {
	terms := []popularityTerm{{Term: "bad data"}, {Term: "music"}}
	for _, title := range []string{"", " ", "123", "free app", "bad\x00data", "\xff", strings.Repeat("A", 1025)} {
		if got := (Discovery{}).candidates(title, "", terms); len(got) != 0 {
			t.Fatal(got)
		}
	}
}

func TestDiscoveryKeepsSpecificPhrasesBeforeBroadWords(t *testing.T) {
	score := 90
	terms := []popularityTerm{{"garden", &score, "LIFESTYLE", 1, "2025-01"}}
	got := (Discovery{}).candidates("Garden Planner: My Yard", "", terms)
	if len(got) < 2 || got[0].Term != "garden planner" || got[0].Score != nil ||
		got[1].Term != "garden" || got[1].Score == nil {
		t.Fatal(got)
	}
	for title, phrase := range map[string]string{
		"Heads or Tails":       "heads or tails",
		"Kitap mı Film mi":     "kitap mı film",
		"Transcriber for Chat": "transcriber for chat",
	} {
		if got := (Discovery{}).candidates(title, "", nil); len(got) == 0 || got[0].Term != phrase {
			t.Fatal(got)
		}
	}
}

func TestDiscoveryLowercaseAcrossSources(t *testing.T) {
	d := Discovery{Locale: "pt-BR"}
	terms := []popularityTerm{
		{Term: "TERAPIA ONLINE", RunID: 7},
		{Term: "SESSÕES DE TERAPIA", RunID: 8},
		{Term: "SAÚDE MENTAL", RunID: 9},
	}
	got := d.candidates("Terapia Online", "Saúde Mental. Diário Pessoal. OCR.", terms)
	seen := map[string]string{}
	for _, c := range got {
		if c.Term != strings.ToLower(c.Term) || seen[c.Term] != "" {
			t.Fatal(c)
		}
		seen[c.Term] = c.Reason
	}
	for term, reason := range map[string]string{
		"terapia online": "title_ads", "terapia": "title",
		"sessões de terapia": "related_ads", "saúde mental": "description_ads",
		"diário pessoal": "description", "ocr": "description",
	} {
		if seen[term] != reason {
			t.Fatal(term, reason, got)
		}
	}
}

func TestDiscoveryLowercaseRespectsSearchByteLimit(t *testing.T) {
	d := Discovery{Locale: "tr"}
	// Each ASCII I expands from one byte to two as a lowercase dotless ı.
	title := strings.Repeat("I", 512)
	got := d.candidates(title, "", nil)
	if len(got) != 1 || got[0].Term != strings.Repeat("ı", 512) {
		t.Fatal(got)
	}
	if got := d.candidates(title+"I", "", nil); len(got) != 0 {
		t.Fatal("oversize term reached the search planner")
	}
}
