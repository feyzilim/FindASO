package apple

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// PopularityQuery selects one complete UTC month. Apple Ads reports by
// country and genre, without a storefront language or an app ID.
type PopularityQuery struct {
	Country string `json:"country"`
	Month   string `json:"month"`
	Genre   string `json:"genre,omitempty"`
	Term    string `json:"term,omitempty"`
	Offset  int    `json:"offset"`
	Limit   int    `json:"limit"`
}

// Apple Ads Search Term Popularity genres differ from catalog categories.
func popularityGenre(genre string) bool {
	switch genre {
	case "BUSINESS", "EDUCATION", "ENTERTAINMENT", "FINANCE", "FOOD_DRINK",
		"GAMES", "HEALTH_FITNESS", "LIFESTYLE", "NEW_PUBLICATION", "PHOTO_VIDEO",
		"PRODUCTIVITY_UTILITIES", "SHOPPING", "SOCIAL_NETWORKING", "SPORTS", "TRAVEL":
		return true
	}
	return false
}

func popularityTerm(term string) bool {
	return strings.TrimSpace(term) != "" && len(term) <= 1024 &&
		utf8.ValidString(term) && !strings.ContainsFunc(term, unicode.IsControl)
}

func (q PopularityQuery) Resolve() (PopularityQuery, error) {
	resolved, _, err := q.resolve(true)
	return resolved, err
}

func (q PopularityQuery) resolve(outbound bool) (PopularityQuery, time.Time, error) {
	sf, err := Storefront(q.Country)
	if err != nil {
		return q, time.Time{}, errors.New("expected an Apple storefront country")
	}
	q.Country = sf.Country
	// Allow old months for offline reprocessing beyond Apple's retention window.
	start, err := time.Parse("2006-01", q.Month)
	if err != nil || start.Year() == 0 || start.AddDate(0, 1, 0).After(time.Now().UTC()) {
		return q, start, errors.New("expected a completed UTC month in YYYY-MM format")
	}
	if q.Genre != "" {
		q.Genre = strings.ToUpper(strings.TrimSpace(q.Genre))
		if !popularityGenre(q.Genre) {
			return q, start, errors.New("unknown Apple Ads search popularity genre")
		}
	}
	if q.Term != "" {
		// Validate the original before normalization can repair malformed bytes.
		// An old request may expand in UTF-8 when converted to lowercase.
		if !popularityTerm(q.Term) {
			return q, start, errors.New("expected a nonblank UTF-8 search term without control characters, up to 1024 bytes")
		}
		q.Term = AdsKeyword(q.Term, q.Country)
		if outbound && len(q.Term) > 1024 {
			return q, start, errors.New("lowercase search term exceeds 1024 bytes")
		}
	}
	// The endpoint's request schema and asc cap pageSize at 5000.
	if q.Offset < 0 || q.Limit < 1 || q.Limit > 5000 {
		return q, start, errors.New("expected a nonnegative offset and a limit between 1 and 5000")
	}
	return q, start, nil
}

func (q PopularityQuery) Body() ([]byte, error) {
	q, start, err := q.resolve(true)
	if err != nil {
		return nil, err
	}
	equal := func(field, value string) map[string]string {
		return map[string]string{"field": field, "operator": "EQUALS", "value": value}
	}
	filters := []map[string]string{equal("countryOrRegion", q.Country)}
	if q.Genre != "" {
		filters = append(filters, equal("genre", q.Genre))
	}
	if q.Term != "" {
		filters = append(filters, equal("searchTerm", q.Term))
	}
	// The v1 endpoint's monthly example returns the scores without a
	// projection. asc rejects a top-level "fields" member for this report.
	return json.Marshal(map[string]any{
		"filters": filters,
		"timeRange": map[string]string{
			"start": start.Format(time.DateOnly), "end": start.AddDate(0, 1, -1).Format(time.DateOnly),
			"granularity": "MONTHLY", "timeZone": "UTC",
		},
		"pagination": map[string]int{"offset": q.Offset, "pageSize": q.Limit},
	})
}

type PopularityRow struct {
	Country    string `json:"countryOrRegion"`
	Month      string `json:"month"`
	Genre      string `json:"genre"`
	Term       string `json:"searchTerm"`
	Rank       *int   `json:"rankInGenre"`
	GenreScore *int   `json:"searchPopularityInGenre"`
	Score      *int   `json:"searchPopularity1to100"`
	Tier       *int   `json:"searchPopularity1to5"`
}

type PopularityPage struct {
	Rows       []PopularityRow `json:"rows"`
	TotalCount *int            `json:"total_count,omitempty"`
}

func (r PopularityRow) valid(q PopularityQuery) bool {
	inRange := func(n *int, max int) bool {
		return n == nil || (*n > 0 && *n <= max)
	}
	return r.Country == q.Country && r.Month == q.Month &&
		popularityGenre(r.Genre) && (q.Genre == "" || q.Genre == r.Genre) &&
		popularityTerm(r.Term) &&
		inRange(r.Rank, math.MaxInt32) && inRange(r.GenreScore, 100) &&
		inRange(r.Score, 100) && inRange(r.Tier, 5)
}

// ParsePopularity validates the whole archived page before exposing rows.
// Never include provider-controlled text or unmarshal errors in worker logs.
func ParsePopularity(body []byte, q PopularityQuery) (PopularityPage, error) {
	q, _, err := q.resolve(false)
	if err != nil {
		return PopularityPage{}, err
	}
	var envelope struct {
		Result struct {
			Rows json.RawMessage `json:"rows"`
		} `json:"result"`
		Error      *json.RawMessage `json:"error"`
		Pagination struct {
			Offset     *int `json:"offset"`
			PageSize   *int `json:"pageSize"`
			TotalCount *int `json:"totalCount"`
		} `json:"pagination"`
	}
	if !utf8.Valid(body) || json.Unmarshal(body, &envelope) != nil || envelope.Error != nil {
		return PopularityPage{}, errors.New("invalid Apple Ads report envelope")
	}
	// Bound allocations even if an invalid page contains millions of nulls.
	dec := json.NewDecoder(bytes.NewReader(envelope.Result.Rows))
	if token, err := dec.Token(); err != nil || token != json.Delim('[') {
		return PopularityPage{}, errors.New("missing Apple Ads result.rows array")
	}
	rows := make([]PopularityRow, 0)
	for dec.More() {
		var row PopularityRow
		if len(rows) >= q.Limit || dec.Decode(&row) != nil || !row.valid(q) {
			return PopularityPage{}, errors.New("invalid or out-of-scope Apple Ads popularity row")
		}
		// Compare only lowercase spellings. Keep exact whitespace, accents
		// and row positions, even when multiple report rows become identical.
		row.Term = AdsKeyword(row.Term, row.Country)
		if q.Term != "" && q.Term != row.Term {
			return PopularityPage{}, errors.New("invalid or out-of-scope Apple Ads popularity row")
		}
		rows = append(rows, row)
	}
	p := envelope.Pagination
	if (p.Offset != nil && *p.Offset != q.Offset) ||
		(p.PageSize != nil && (*p.PageSize < len(rows) || *p.PageSize > q.Limit)) ||
		(p.TotalCount != nil && (*p.TotalCount < 0 || (len(rows) == 0 && *p.TotalCount > q.Offset) ||
			(len(rows) != 0 && *p.TotalCount-q.Offset < len(rows)))) {
		return PopularityPage{}, errors.New("inconsistent Apple Ads pagination")
	}
	return PopularityPage{Rows: rows, TotalCount: p.TotalCount}, nil
}
