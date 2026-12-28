package search

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"findaso/internal/apple"
	"golang.org/x/text/unicode/norm"
)

const formula = 2

// Store all inputs and unrounded components, even for incomplete measurements.
type contender struct {
	ID         int64      `json:"track_id"`
	Position   int        `json:"position"`
	Name       string     `json:"title"`
	Subtitle   *string    `json:"subtitle"`
	SubtitleAt *time.Time `json:"subtitle_at,omitempty"`
	Attempt    *int64     `json:"subtitle_attempt,omitempty"`
	Count      *int64     `json:"ratings"`
	Stars      *float64   `json:"stars"`
	Age        *int       `json:"age_days,omitempty"`
	Released   string     `json:"release_date,omitempty"`
	Updated    string     `json:"version_date,omitempty"`
	Category   bool       `json:"category_match,omitempty"`
	Developer  bool       `json:"developer_match,omitempty"`
	Match      string     `json:"match"`
	Variant    string     `json:"variant,omitempty"`
	M          float64    `json:"metadata"`
	MaxM       float64    `json:"metadata_max"`
	G          *float64   `json:"strength"`
	C          *float64   `json:"competition"`
	MaxC       *float64   `json:"competition_max"`
	CanFetch   bool       `json:"can_fetch,omitempty"`
	page       apple.ProductPage
	version    string
}
type scores struct {
	Difficulty *int `json:"difficulty"`
	Max        *int `json:"difficulty_max"`
	First      *int `json:"top1_difficulty"`
	FirstMax   *int `json:"top1_max"`
}
type analysis struct {
	scores
	Ratings    scores           `json:"ratings_only"`
	TitlesOnly scores           `json:"titles_only"`
	Rivals     []contender      `json:"rivals"`
	Variants   []string         `json:"variants,omitempty"`
	Distinct   int              `json:"distinct"`
	Covered    int              `json:"covered"`
	Titles     int              `json:"titles"`
	Signal     string           `json:"signal,omitempty"`
	Without    map[int64]scores `json:"excluding"`
}

func words(s, locale string) string {
	s = apple.KeywordKey(apple.LowerKeyword(norm.NFKC.String(s), locale))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	}), " ")
}

func phrase(query, field string) (first, anywhere bool) {
	if query == "" {
		return false, false
	}
	// Permit contiguous CJK phrases, never one-character substring matches.
	if utf8.RuneCountInString(query) >= 2 && strings.IndexFunc(query, func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
	}) >= 0 {
		return strings.HasPrefix(field, query), strings.Contains(field, query)
	}
	return strings.HasPrefix(field+" ", query+" "), strings.Contains(" "+field+" ", " "+query+" ")
}

func metadata(query, title, subtitle string) (float64, string) {
	if query == "" {
		return 0, "none"
	}
	if title == query {
		return 100, "title"
	}
	if start, found := phrase(query, title); start {
		return 95, "title_start"
	} else if found {
		return 85, "title_inside"
	}
	if start, found := phrase(query, subtitle); start {
		return 75, "subtitle_start"
	} else if found {
		return 65, "subtitle_inside"
	}
	parts := strings.Fields(query)
	slices.Sort(parts)
	parts = slices.Compact(parts)
	found := 0
	for _, w := range parts {
		_, inTitle := phrase(w, title)
		_, inSub := phrase(w, subtitle)
		if inTitle || inSub {
			found++
		}
	}
	if found == len(parts) {
		return 50, "split"
	}
	if found > 0 {
		return 35 * float64(found) / float64(len(parts)), "partial"
	}
	return 0, "none"
}

func strength(count *int64, stars *float64) *float64 {
	if count == nil || *count < 0 {
		return nil
	}
	n := float64(*count)
	g := math.Min(100, 20*math.Log10(1+n))
	if stars != nil && *stars >= 1 && *stars <= 5 {
		g += .1 * n / (n + 50) * (25*(*stars-1) - g)
	}
	return &g
}

func competition(m, g float64) *float64 {
	v := .55*m + .30*g + .15*m*g/100
	return &v
}

func (a *contender) measure(query, locale string, variants []string) {
	title, sub := words(a.Name, locale), ""
	if a.Subtitle != nil {
		sub = words(*a.Subtitle, locale)
	}
	a.M, a.Match = metadata(query, title, sub)
	a.Variant = ""
	for _, v := range variants {
		if m, match := metadata(v, title, sub); .8*m > a.M {
			a.M, a.Match, a.Variant = .8*m, match, v
		}
	}
	a.MaxM = a.M
	if a.Subtitle == nil {
		a.MaxM = max(a.M, 75)
	}
	a.CanFetch = a.MaxM > a.M && a.page.URL() != ""
	a.G = strength(a.Count, a.Stars)
	a.C, a.MaxC = nil, nil
	if a.G != nil && query != "" && title != "" {
		a.C = competition(a.M, *a.G)
		a.MaxC = competition(a.MaxM, *a.G)
	}
}

func aggregate(rivals []contender) scores {
	if len(rivals) < 10 {
		return scores{}
	}
	seen := map[int64]bool{}
	var lo, hi [10]float64
	for i, r := range rivals[:10] {
		if seen[r.ID] || r.C == nil {
			return scores{}
		}
		seen[r.ID] = true
		lo[i], hi[i] = *r.C, *r.MaxC
	}
	rounded := func(x float64) *int { n := int(math.Round(x)); return &n }
	entry := func(v [10]float64) *int {
		slices.Sort(v[:])
		return rounded(.65*(.75*v[2]+.25*v[3]) + .35*(v[4]+v[5])/2)
	}
	return scores{entry(lo), entry(hi), rounded(slices.Max(lo[:3])), rounded(slices.Max(hi[:3]))}
}

func analyze(term, locale string, rivals []contender, variants []string) analysis {
	a := analysis{Variants: variants, Rivals: rivals, Without: map[int64]scores{}}
	query := words(term, locale)
	seen := map[int64]bool{}
	exact, matched, whole := 0, 0, false
	for i := range rivals {
		r := &rivals[i]
		r.measure(query, locale, variants)
		if i >= 10 || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		if words(r.Name, locale) == "" || query == "" {
			continue
		}
		if r.M == r.MaxM {
			a.Covered++
		}
		if r.M >= 85 {
			a.Titles++
		}
		if r.M > 0 {
			matched++
		}
		if r.M >= 65 && r.Variant == "" {
			exact++
		}
		if r.M == 100 {
			whole = true
		}
	}
	a.Distinct = len(seen)
	a.scores = aggregate(rivals)
	if a.Difficulty != nil {
		// Baselines use the same ten products, observation and quantiles.
		baseline := slices.Clone(rivals[:10])
		for i := range baseline {
			r := &baseline[i]
			r.C, r.MaxC = r.G, r.G
		}
		a.Ratings = aggregate(baseline)
		for i := range baseline {
			r := &baseline[i]
			m, _ := metadata(query, words(r.Name, locale), "")
			r.C = competition(m, *r.G)
			r.MaxC = r.C
		}
		a.TitlesOnly = aggregate(baseline)
	}
	switch {
	case whole:
		a.Signal = "name"
	case a.Covered == 10 && matched == 0:
		a.Signal = "gap"
	case a.Covered == 10 && exact == 1:
		a.Signal = "single"
	}
	// The eleventh result only enters a personal estimate, replacing the target.
	for id := range seen {
		rest := make([]contender, 0, 10)
		for _, r := range rivals {
			if r.ID != id {
				rest = append(rest, r)
			}
		}
		a.Without[id] = aggregate(rest)
	}
	return a
}
