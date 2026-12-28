package search

import (
	"reflect"
	"strings"
	"testing"

	"findaso/internal/apple"
)

func TestDescriptionFeaturesAreLocalAndDistinct(t *testing.T) {
	desc := "Scan receipts and organize expenses.\r\n• Photo to PDF: Keep your photos safe.\n" +
		"Kan basıncı. KAN BASINCI.\nCafé menus. Cafe\u0301 menus.\nAI translator. OCR. Receipt Box."
	d := Discovery{Locale: "tr"}
	got := d.candidates("Receipt Box", desc, nil)
	if !reflect.DeepEqual(got, d.candidates("Receipt Box", desc, nil)) {
		t.Fatal("unstable candidate ordering")
	}
	seen := map[string]string{}
	for _, c := range got {
		key := apple.KeywordKey(c.Term)
		if seen[key] != "" || c.Score != nil || (apple.Query{Country: "TR", Term: c.Term}).Validate() != nil {
			t.Fatal(c)
		}
		seen[key] = c.Reason
	}
	for _, term := range []string{"scan receipts", "organize expenses", "photo to pdf", "kan basıncı", "café menus", "aı translator", "ocr"} {
		if seen[term] != "description" {
			t.Fatal(term, got)
		}
	}
	if seen["kan basinci"] != "" || seen["receipt box"] != "title" || got[0].Term != "receipt box" {
		t.Fatal(got)
	}
}

func TestDescriptionAdsMustMatchWholeTerm(t *testing.T) {
	low, high := 37, 98
	terms := []popularityTerm{
		{"meal planner", &low, "FOOD_DRINK", 11, "2025-03"},
		{"Meal Planner", &high, "FOOD_DRINK", 10, "2025-02"},
		{"meal delivery", &high, "FOOD_DRINK", 10, "2025-02"},
		{"garden planner", &high, "LIFESTYLE", 10, "2025-02"},
	}
	got := (Discovery{}).candidates("Kitchen", "Make daily meal planner suggestions with friends.", terms)
	want := []candidate{{Term: "meal planner", Reason: "description_ads", Score: &low, Genre: "FOOD_DRINK", AdsRunID: 11, AdsMonth: "2025-03"}, {Term: "kitchen", Reason: "title"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

func TestDescriptionRejectsNoiseAndCrossBoundaryPhrases(t *testing.T) {
	desc := "Photo. Editor.\nPhoto: Editor.\n" +
		"Privacy policy: secret report.\nSubscription: hidden offer.\nAbonelik koşulları: gizli belge.\n" +
		"Contact: info@example.com\nhttps://example.org/secret/report\nwww.example.org/private/data\n" +
		"Only the best free app.\n123 456.\n" + strings.Repeat("x", 70) + " tracker."
	var terms []popularityTerm
	for _, term := range []string{"photo editor", "editor photo", "secret report", "hidden offer", "gizli belge", "private data", "example", "info", "free app"} {
		terms = append(terms, popularityTerm{Term: term, RunID: 5})
	}
	for _, title := range []string{"Journal", "", "bad\x00title"} {
		if got := (Discovery{}).candidates(title, desc, terms); !reflect.DeepEqual(got, (Discovery{}).candidates(title, "", terms)) {
			t.Fatal(got)
		}
	}
}

func TestDescriptionInputBoundaries(t *testing.T) {
	for _, text := range []string{"", "\t \r\n", "bad\x00data", "\xff", strings.Repeat("x", 16*1024+1)} {
		if usableDescription(text) {
			t.Fatal(len(text))
		}
	}
	text := strings.Repeat("Bir uygulama.\n", 120) + "Sesli mesaj.\nDosya yönetimi."
	if !usableDescription(text) || len((Discovery{}).candidates("Notlar", text, nil)) < 3 {
		t.Fatal("lost multiline text")
	}
}

func TestDescriptionLineSeparatorsAndWeakAdsMatches(t *testing.T) {
	ads := []popularityTerm{{Term: "voice editor"}, {Term: "message"}}
	for _, sep := range []string{"\r\n", "\n", "\u0085", "\u2028", "\u2029"} {
		got := (Discovery{}).candidates("Journal", "Voice"+sep+"Editor. This message appears in prose.", ads)
		if len(got) != 1 || got[0].Term != "journal" {
			t.Fatalf("unexpected candidate across %q or from incidental word: %+v", sep, got)
		}
	}
}

func TestDiscoveryTurkishCaseAndSharedWatchKeys(t *testing.T) {
	d := Discovery{Locale: "tr"}
	terms := []popularityTerm{{Term: "kan basıncı", RunID: 5}}
	got := d.candidates("Ölçüm", "KAN BASINCI. Kan basıncı.", terms)
	if len(got) != 2 || got[0].Term != "kan basıncı" || got[0].Reason != "description_ads" || got[1].Term != "ölçüm" {
		t.Fatal(got)
	}
	got = d.candidates("İlaç Takibi", "ilaç takibi. ISI ölçer. isi ölçer.", nil)
	seen := map[string]bool{}
	for _, c := range got {
		key := apple.KeywordKey(c.Term)
		if seen[key] || key == "ilaç takibi" && c.Reason != "title" {
			t.Fatal(got)
		}
		seen[key] = true
	}
	if len(seen) != 5 || !seen["ilaç takibi"] || !seen["ısı ölçer"] || !seen["isi ölçer"] {
		t.Fatal(got)
	}
}

func TestDescriptionSeparatesFeaturesFromDisclaimers(t *testing.T) {
	for _, tc := range []struct {
		locale, text, feature, unwanted string
	}{
		{"en-US", "Send a voice message. No phone number required.\nDisclaimer\nSecret storage.", "voice message", "phone number"},
		{"tr", "Sesli mesaj gönder. Bir uzman görüşünün yerini tutmaz.\nÖNEMLİ\nSecret storage.", "sesli mesaj", "yerini tutmaz"},
		{"en-US", "Camera Scanner: Capture every detail in a long sentence, random fragment, and store a copy.", "camera scanner", "random fragment"},
	} {
		d := Discovery{Locale: tc.locale}
		got := d.candidates("Journal", tc.text, []popularityTerm{{Term: "secret storage", RunID: 1}})
		for _, c := range got {
			if apple.KeywordKey(c.Term) == tc.unwanted || apple.KeywordKey(c.Term) == "secret storage" {
				t.Fatal(got)
			}
		}
		if len(got) != 2 || apple.KeywordKey(got[0].Term) != tc.feature {
			t.Fatal(got)
		}
	}
}

func TestDiscoveryRequiresMoreThanAGenericTitleLink(t *testing.T) {
	d := Discovery{Locale: "tr"}
	terms := []popularityTerm{
		{Term: "online oyunlar", RunID: 2},
		{Term: "online ders", RunID: 2},
		{Term: "ders programı", RunID: 2},
	}
	got := d.candidates("Online Ders", "Hangi özellikleri (sesli okuma, yazılı sınav) seçersin?", terms)
	seen := map[string]string{}
	for _, c := range got {
		seen[apple.KeywordKey(c.Term)] = c.Reason
	}
	if seen["online oyunlar"] != "" || seen["online ders"] != "title_ads" || seen["ders programı"] != "related_ads" ||
		seen["online"] != "title" || seen["sesli okuma"] != "description" || seen["yazılı sınav"] != "description" {
		t.Fatal(got)
	}
}
