package search

import (
	"strconv"

	"findaso/internal/apple"
	"findaso/internal/apple/locales"
)

// A filter can select all languages in a country or one language across countries.
func filterCountry(country, locale string) (string, error) {
	if country != "" {
		sf, err := apple.Storefront(country)
		if err != nil || (locale != "" && !sf.Supports(locale)) {
			return "", ErrWatchQuery
		}
		return sf.Country, nil
	}
	if locale != "" {
		for _, sf := range locales.All() {
			if sf.Supports(locale) {
				return "", nil
			}
		}
		return "", ErrWatchQuery
	}
	return "", nil
}

// Missing measurements are distinct from a measured zero. Active bounds
// include both endpoints and can't be combined with a missing-only filter.
type MetricRange struct {
	Min, Max *int
	Unknown  bool
}

func (r MetricRange) active() bool { return r != (MetricRange{}) }

func (r MetricRange) valid(low, high int) bool {
	if r.Unknown {
		return r.Min == nil && r.Max == nil
	}
	return (r.Min == nil || *r.Min >= low && *r.Min <= high) &&
		(r.Max == nil || *r.Max >= low && *r.Max <= high) &&
		(r.Min == nil || r.Max == nil || *r.Min <= *r.Max)
}

type KeywordFilters struct {
	TrackID                                 int64 // optional tracked app for cross-app keyword lists
	Rank, Popularity, Difficulty, Discovery MetricRange
}

func (f KeywordFilters) Valid(history bool) bool {
	return f.TrackID >= 0 && f.Rank.valid(1, apple.MaxResults) && f.Popularity.valid(0, 100) && f.Difficulty.valid(0, 100) &&
		(!f.Discovery.active() || history && f.Discovery.valid(0, 100))
}

// Column expressions are constants from the enclosing query. Values are
// bound separately and unused metrics require no extra joins.
func (f KeywordFilters) conditions(rank string, args *[]any) string {
	var sql string
	add := func(col string, r MetricRange) {
		if r.Unknown {
			sql += " AND " + col + " IS NULL"
			return
		}
		bind := func(op string, n *int) {
			if n == nil {
				return
			}
			*args = append(*args, *n)
			sql += " AND " + col + op + "$" + strconv.Itoa(len(*args)) + "::int"
		}
		bind(">=", r.Min)
		bind("<=", r.Max)
	}
	add(rank, f.Rank)
	add("pop.score", f.Popularity)
	add("kd.difficulty_score", f.Difficulty)
	add("k.discovery_score", f.Discovery)
	return sql
}
