package locales

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/language"
)

func TestSnapshotCoverage(t *testing.T) {
	countries, tags := map[string]bool{}, map[string]bool{}
	pairs := 0
	for _, s := range All() {
		if len(s.Country) != 2 || strings.ToUpper(s.Country) != s.Country || countries[s.Country] || s.Name == "" {
			t.Fatalf("invalid or duplicate storefront: %+v", s)
		}
		if s.Country != "XK" && language.MustParseRegion(s.Country).ISO3() != s.ISO3 {
			t.Fatalf("unexpected code mapping: %+v", s)
		}
		countries[s.Country] = true
		seen := map[string]bool{}
		for _, tag := range append([]string{s.Default}, s.Additional...) {
			if tag == "" || seen[tag] || !s.Supports(tag) {
				t.Fatalf("invalid or duplicate locale %q for %s", tag, s.Country)
			}
			seen[tag], tags[tag] = true, true
			pairs++
		}
	}
	if len(countries) != 175 || len(tags) != 50 || pairs != 311 {
		t.Fatalf("unexpected coverage: %d storefronts, %d locales, %d pairs", len(countries), len(tags), pairs)
	}
}

func TestMetadataLocalesByStorefront(t *testing.T) {
	for _, tc := range []struct {
		country, iso3, primary string
		others                 []string
	}{
		{"AT", "AUT", "de-DE", []string{"en-GB"}},
		{"DE", "DEU", "de-DE", []string{"en-GB"}},
		{"TR", "TUR", "en-GB", []string{"tr"}},
		{"CA", "CAN", "en-CA", []string{"fr-CA"}},
		{"JP", "JPN", "ja", []string{"en-US"}},
		{"CH", "CHE", "de-DE", []string{"en-GB", "fr-FR", "it"}},
		{"CN", "CHN", "zh-Hans", []string{"en-GB"}},
		{"IN", "IND", "en-GB", []string{"bn-BD", "gu-IN", "hi", "kn-IN", "ml-IN", "mr-IN", "or-IN", "pa-IN", "ta-IN", "te-IN", "ur-PK"}},
		{"XK", "XKS", "en-GB", []string{}},
		{"GB", "GBR", "en-GB", []string{}},
	} {
		got, ok := Lookup(tc.country)
		if !ok || got.Country != tc.country || got.ISO3 != tc.iso3 || got.Default != tc.primary ||
			got.Additional == nil || !slices.Equal(got.Additional, tc.others) {
			t.Errorf("unexpected %s storefront: %+v", tc.country, got)
		}
	}
	at, _ := Lookup("AT")
	if at.Supports("de-AT") || at.Supports("en-US") || at.Supports("") {
		t.Error("inferred an unsupported localization")
	}
	for _, code := range []string{"AQ", "UK", "ZZ", ""} {
		if s, ok := Lookup(code); ok || s.Supports("") || s.Supports("en-GB") {
			t.Errorf("inferred a storefront for %q", code)
		}
	}
}

func TestSnapshotImmutable(t *testing.T) {
	for _, s := range All() {
		if s.Country == "AT" {
			s.Additional[0] = "changed"
		}
	}
	at, _ := Lookup("AT")
	if !at.Supports("en-GB") {
		t.Fatal("All exposed the snapshot")
	}
	at.Additional[0] = "changed"
	again, _ := Lookup("AT")
	if !again.Supports("en-GB") {
		t.Fatal("Lookup exposed the snapshot")
	}
}
