package apple

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// LookupBatchSize is a FindASO policy, not a guaranteed Apple API maximum.
const LookupBatchSize = 20

type LookupQuery struct {
	IDs                       []int64
	Country, Locale, Language string
}

func lookupIDs(ids []int64) ([]int64, error) {
	unique := slices.Clone(ids)
	slices.Sort(unique)
	unique = slices.Compact(unique)
	if len(unique) == 0 || len(unique) > LookupBatchSize || unique[0] <= 0 {
		return nil, fmt.Errorf("lookup requires 1 to %d distinct positive track IDs", LookupBatchSize)
	}
	return unique, nil
}

func (q LookupQuery) Resolve() (LookupQuery, error) {
	var err error
	q.IDs, err = lookupIDs(q.IDs)
	if err != nil {
		return q, err
	}
	q.Country, q.Locale, q.Language, err = resolveLocale(q.Country, q.Locale, q.Language)
	return q, err
}

func (q LookupQuery) URL() string {
	q, err := q.Resolve()
	if err != nil {
		return ""
	}
	return q.url()
}

func (q LookupQuery) url() string {
	ids := make([]string, len(q.IDs))
	for i, id := range q.IDs {
		ids[i] = strconv.FormatInt(id, 10)
	}
	params := url.Values{
		"country": {q.Country},
		"id":      {strings.Join(ids, ",")},
		"lang":    {q.Language},
	}
	return "https://itunes.apple.com/lookup?" + params.Encode()
}

// Lookup fetches bytes for archival. Call ParseLookup only after saving them.
func (c *Client) Lookup(ctx context.Context, q LookupQuery) (Response, error) {
	q, err := q.Resolve()
	if err != nil {
		return Response{}, err
	}
	return c.get(ctx, q.url())
}

// ParseLookup keeps Apple's order. A response may omit IDs or reorder them.
// Match applications by trackId and reject ambiguous or unrelated results.
func ParseLookup(body []byte, ids []int64) ([]Result, error) {
	expected, err := lookupIDs(ids)
	if err != nil {
		return nil, err
	}
	rows, err := Parse(body)
	if err != nil {
		return nil, err
	}
	if len(rows) > len(expected) {
		return nil, errors.New("too many Apple Lookup results")
	}
	seen := make(map[int64]bool, len(rows))
	for _, row := range rows {
		if !slices.Contains(expected, row.TrackID) || seen[row.TrackID] {
			return nil, fmt.Errorf("unexpected or duplicate Apple Lookup trackId %d", row.TrackID)
		}
		seen[row.TrackID] = true
		var item struct {
			Kind        string `json:"kind"`
			WrapperType string `json:"wrapperType"`
		}
		if err := json.Unmarshal(row.Raw, &item); err != nil {
			return nil, fmt.Errorf("invalid Apple Lookup type for trackId %d: %w", row.TrackID, err)
		}
		if (item.Kind == "" && item.WrapperType == "") ||
			(item.Kind != "" && item.Kind != "software") ||
			(item.WrapperType != "" && item.WrapperType != "software") {
			return nil, fmt.Errorf("expected software in Apple Lookup for trackId %d", row.TrackID)
		}
	}
	return rows, nil
}
