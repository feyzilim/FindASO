package search

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"findaso/internal/apple"
)

type popularityTerm struct {
	Term  string
	Score *int
	Genre string
	RunID int64
	Month string
}

type candidate struct {
	Coverage       string   `json:"popularity_coverage_month,omitempty"`
	Status         string   `json:"popularity_status,omitempty"`
	DiscoveryScore int      `json:"discovery_score"`
	Sources        []string `json:"sources,omitempty"`
	Key            string   `json:"keyword_key,omitempty"`
	Term           string   `json:"term"`
	Reason         string   `json:"reason"`
	Score          *int     `json:"score"`
	Genre          string   `json:"genre,omitempty"`
	AdsRunID       int64    `json:"ads_run_id,omitempty"`
	AdsMonth       string   `json:"ads_month,omitempty"`
}

func discoveryText(s string) bool {
	return len(s) <= 1024 && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

func wordBreak(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
}

func filler(word string) bool {
	switch word {
	case "a", "an", "the", "and", "or", "for", "of", "to", "in", "on", "with", "by", "ve", "için", "mi", "mı", "mu", "mü",
		"app", "apps", "free", "pro", "plus", "ios", "iphone", "ipad":
		return true
	}
	return !strings.ContainsFunc(word, unicode.IsLetter)
}

// Use short modifiers in phrases ("AI translator"), but never as the
// sole link between an app and an otherwise unrelated popular query.
func anchor(word string) bool {
	return !filler(word) && (utf8.RuneCountInString(word) >= 3 ||
		strings.ContainsFunc(word, func(r rune) bool { return unicode.Is(unicode.Han, r) }))
}

// A delivery channel alone says little about what an app does. Preserve
// literal title searches while excluding these as the sole link to Ads.
func relatedAnchor(word string) bool {
	switch word {
	case "online", "offline", "mobile", "mobil", "digital", "dijital":
		return false
	}
	return anchor(word)
}

type suggestion struct {
	candidate
	key        string
	priority   int
	mentions   int
	standalone bool
}

const (
	scoredPhrase = iota
	leadingPhrase
	scoredWord
	titlePhrase
	descriptionAdsPhrase
	descriptionPhrase
	descriptionAdsWord
	relatedPhrase
	titleWord
	descriptionWord
	needsAds
)

// Fold only after resolving Turkish dotted and dotless I.
func (d Discovery) candidateKey(s string) string {
	if d.Locale == "tr" {
		s = apple.LowerKeyword(s, d.Locale)
	}
	return apple.KeywordKey(s)
}

func (d Discovery) titleSuggestions(title string) (map[string]*suggestion, map[string]bool) {
	anchors := make(map[string]bool)
	found := make(map[string]*suggestion)
	// Don't join tokens across subtitle separators such as ":" or "-".
	for partIndex, part := range strings.FieldsFunc(title, func(r rune) bool { return wordBreak(r) && !unicode.IsSpace(r) }) {
		words := strings.Fields(part)
		for i, word := range words {
			token := d.candidateKey(word)
			if filler(token) {
				continue
			}
			anchors[token] = relatedAnchor(token)
			for j := i; j < min(i+3, len(words)); j++ {
				if (i == j && !anchor(token)) || filler(d.candidateKey(words[j])) {
					continue
				}
				phrase := strings.Join(words[i:j+1], " ")
				key := d.candidateKey(phrase)
				if p := found[key]; p != nil {
					p.Term = min(p.Term, phrase)
					continue
				}
				priority := titlePhrase
				if i == j {
					priority = titleWord
				} else if partIndex == 0 && i == 0 {
					// A specific opening phrase can outrank a broad scored word.
					priority = leadingPhrase
				}
				found[key] = &suggestion{candidate: candidate{Term: phrase, Reason: "title"}, key: key, priority: priority}
			}
		}
	}
	return found, anchors
}

// Only the title can connect an app to related Ads terms. Descriptions
// support exact matches so a common word cannot fan out into new queries.
func (d Discovery) candidates(title, description string, terms []popularityTerm) []candidate {
	if !discoveryText(title) || strings.TrimSpace(title) == "" {
		return []candidate{}
	}
	found, anchors := d.titleSuggestions(title)
	d.addDescription(found, description)
	if len(found) == 0 {
		return []candidate{}
	}
	for _, term := range terms {
		if !discoveryText(term.Term) {
			continue
		}
		key := d.candidateKey(term.Term)
		p := found[key]
		if p != nil {
			// The caller supplies the latest report row first.
			switch p.Reason {
			case "title":
				p.Reason = "title_ads"
				p.priority = scoredPhrase
				if !strings.Contains(key, " ") {
					p.priority = scoredWord
				}
			case "description":
				p.Reason = "description_ads"
				p.priority = descriptionAdsPhrase
				if !strings.Contains(key, " ") {
					p.priority = descriptionAdsWord
				}
			default:
				continue
			}
		} else {
			words := strings.FieldsFunc(key, wordBreak)
			if len(words) < 2 || len(words) > 4 || !slices.ContainsFunc(words, func(word string) bool { return anchors[word] }) {
				continue
			}
			p = &suggestion{candidate: candidate{Reason: "related_ads"}, key: key, priority: relatedPhrase}
			found[key] = p
		}
		p.Term, p.Score, p.Genre, p.AdsRunID, p.AdsMonth = term.Term, term.Score, term.Genre, term.RunID, term.Month
	}

	score := func(p *suggestion) int {
		if p.Score != nil {
			return *p.Score
		}
		return 0
	}
	maps.DeleteFunc(found, func(_ string, p *suggestion) bool { return p.priority == needsAds })
	ordered := slices.SortedFunc(maps.Values(found), func(a, b *suggestion) int {
		return cmp.Or(cmp.Compare(a.priority, b.priority), cmp.Compare(score(b), score(a)),
			cmp.Compare(b.mentions, a.mentions), cmp.Compare(a.key, b.key))
	})
	out := make([]candidate, 0, len(ordered))
	seen := make(map[string]bool, len(ordered))
	for _, p := range ordered {
		// Keep the original casing for feature detection (e.g. OCR), then
		// deduplicate the exact lowercase terms that Search will receive.
		p.Term = apple.LowerKeyword(p.Term, d.Locale)
		if !discoveryText(p.Term) || strings.TrimSpace(p.Term) == "" {
			continue // Unicode casing can expand a term beyond the byte limit.
		}
		key := apple.KeywordKey(p.Term)
		if !seen[key] {
			out = append(out, p.candidate)
			seen[key] = true
		}
	}
	return out
}
