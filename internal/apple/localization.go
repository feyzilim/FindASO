package apple

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"findaso/internal/apple/locales"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// LowerKeyword is the spelling used for storage, display and Search.
// Case folding is deliberately separate: Straße must not become strasse.
func LowerKeyword(term, locale string) string {
	lang := language.Und
	if locale == "tr" {
		lang = language.Turkish
	}
	return norm.NFC.String(cases.Lower(lang).String(norm.NFC.String(term)))
}

// Popularity reports select a storefront without a locale.
func AdsKeyword(term, country string) string {
	if country == "TR" {
		return LowerKeyword(term, "tr")
	}
	return LowerKeyword(term, "")
}

// KeywordKey is for comparison only. Never substitute it for the actual search term.
func KeywordKey(term string) string {
	return norm.NFC.String(cases.Fold().String(strings.Join(strings.Fields(term), " ")))
}

func Storefront(country string) (locales.Storefront, error) {
	code := strings.ToUpper(strings.TrimSpace(country))
	if code == "UK" {
		code = "GB"
	}
	if len(code) == 3 {
		for _, sf := range locales.All() {
			if sf.ISO3 == code {
				return sf, nil
			}
		}
	}
	if sf, ok := locales.Lookup(code); ok {
		return sf, nil
	}
	return locales.Storefront{}, fmt.Errorf("unknown Apple storefront %q (use locales to see all countries)", country)
}

// SearchLang is an explicit request hint. Only en_us and ja_jp are documented
// for iTunes Search. An ASC locale never changes the storefront or proves
// which language the response actually used.
func SearchLang(locale string) string {
	switch locale {
	case "zh-Hans":
		return "zh_cn"
	case "zh-Hant":
		return "zh_tw"
	case "no":
		return "no_no"
	}
	if !strings.Contains(locale, "-") {
		region, _ := language.Make(locale).Region()
		return strings.ToLower(locale + "_" + region.String())
	}
	return strings.ToLower(strings.ReplaceAll(locale, "-", "_"))
}

var ErrShortKeyword = errors.New("search term must contain at least two letters or digits")

// HasMinKeywordLength counts the actual spelling, not its folded key (ß → ss).
// A combining mark, punctuation or whitespace cannot pad a one-letter term.
func HasMinKeywordLength(term string) bool {
	n := 0
	for _, r := range norm.NFC.String(term) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
			if n == 2 {
				return true
			}
		}
	}
	return false
}

func (q Query) Resolve() (Query, error) {
	if strings.TrimSpace(q.Term) == "" || len(q.Term) > 1024 || !utf8.ValidString(q.Term) || strings.ContainsFunc(q.Term, unicode.IsControl) {
		return q, errors.New("search term must be nonblank UTF-8 without control characters, up to 1024 bytes")
	}
	var err error
	q.Country, q.Locale, q.Language, err = resolveLocale(q.Country, q.Locale, q.Language)
	if err != nil {
		return q, err
	}
	q.Term = LowerKeyword(q.Term, q.Locale)
	if !HasMinKeywordLength(q.Term) {
		return q, ErrShortKeyword
	}
	if len(q.Term) > 1024 {
		return q, errors.New("lowercase keyword exceeds 1024 bytes")
	}
	return q, nil
}

// Search and Lookup use the same storefront and locale selection. The language
// hint never changes the country, even for a shared locale such as en-GB.
func resolveLocale(country, locale, languageHint string) (string, string, string, error) {
	sf, err := Storefront(country)
	if err != nil {
		return country, locale, languageHint, err
	}
	selected := locale
	if selected == "" {
		selected = languageHint
	}
	if selected == "" {
		selected = sf.Default
	}
	key := strings.ReplaceAll(strings.ToLower(selected), "-", "_")
	for _, candidate := range append([]string{sf.Default}, sf.Additional...) {
		wire := SearchLang(candidate)
		if strings.ReplaceAll(strings.ToLower(candidate), "-", "_") == key || wire == key {
			if languageHint != "" && !strings.EqualFold(strings.ReplaceAll(languageHint, "-", "_"), wire) && locale != "" {
				return sf.Country, locale, languageHint, errors.New("conflicting language and locale")
			}
			return sf.Country, candidate, wire, nil
		}
	}
	return sf.Country, locale, languageHint, fmt.Errorf("locale %q is unavailable in %s (default %s, additional %v)", selected, sf.Country, sf.Default, sf.Additional)
}

func (q Query) Validate() error { _, err := q.Resolve(); return err }
