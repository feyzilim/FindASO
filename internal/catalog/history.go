package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
)

type LookupObservation struct {
	AttemptID  int64     `json:"attempt_id"`
	ReceivedAt time.Time `json:"received_at"`
	Returned   bool      `json:"returned"`
}

type AppDetail struct {
	TrackID         int64              `json:"track_id"`
	Country         string             `json:"country"`
	Locale          string             `json:"locale"`
	Source          string             `json:"source"`
	WatchID         int64              `json:"watch_id,omitempty"`
	AttemptID       int64              `json:"attempt_id"`
	ReceivedAt      time.Time          `json:"received_at"`
	ContentLanguage *string            `json:"content_language,omitempty"`
	Metadata        json.RawMessage    `json:"metadata"`
	LatestLookup    *LookupObservation `json:"latest_lookup,omitempty"`
	Stale           bool               `json:"stale"`
}

// Detail reads one database snapshot. Prefer the newest successful Lookup
// even if a newer Search has a different description. If no Lookup has ever
// returned this ID, fall back to a labelled Search sighting.
func Detail(ctx context.Context, pool *pgxpool.Pool, trackID int64, country, locale string) (AppDetail, error) {
	q, err := (apple.LookupQuery{IDs: []int64{trackID}, Country: country, Locale: locale}).Resolve()
	if err != nil {
		return AppDetail{}, err
	}
	d := AppDetail{TrackID: trackID, Country: q.Country, Locale: q.Locale}
	var latest LookupObservation
	err = pool.QueryRow(ctx, `
		WITH best AS (
			SELECT * FROM app_observations
			WHERE track_id=$1 AND country=$2 AND locale=$3 AND version_id IS NOT NULL
			ORDER BY source, received_at DESC, attempt_id DESC LIMIT 1
		), latest AS (
			SELECT * FROM app_observations
			WHERE track_id=$1 AND country=$2 AND locale=$3 AND source='lookup'
			ORDER BY received_at DESC, attempt_id DESC LIMIT 1
		)
		SELECT coalesce(b.source,'lookup'),coalesce(b.watch_id,0),h.attempt_id,h.received_at,
		       h.content_language,v.metadata,coalesce(l.attempt_id,0),coalesce(l.received_at,h.received_at),
		       l.version_id IS NOT NULL
		FROM (VALUES (1)) seed
		LEFT JOIN best b ON true
		LEFT JOIN latest l ON true
		JOIN http_responses h ON h.attempt_id=coalesce(b.attempt_id,l.attempt_id)
		LEFT JOIN app_versions v ON v.id=b.version_id`, trackID, q.Country, q.Locale).
		Scan(&d.Source, &d.WatchID, &d.AttemptID, &d.ReceivedAt, &d.ContentLanguage, &d.Metadata,
			&latest.AttemptID, &latest.ReceivedAt, &latest.Returned)
	if latest.AttemptID != 0 {
		d.LatestLookup = &latest
		d.Stale = d.Source == "lookup" && !latest.Returned && d.Metadata != nil
	}
	return d, err
}

type FieldValue struct {
	Present bool `json:"present"`
	Value   any  `json:"value"`
}

type Change struct {
	Field             string     `json:"field"`
	PreviousAttemptID int64      `json:"previous_attempt_id"`
	AttemptID         int64      `json:"attempt_id"`
	PreviousAt        time.Time  `json:"previous_at"`
	ObservedAt        time.Time  `json:"observed_at"`
	Before            FieldValue `json:"before"`
	After             FieldValue `json:"after"`
}

type History struct {
	TrackID      int64               `json:"track_id"`
	Country      string              `json:"country"`
	Locale       string              `json:"locale"`
	Source       string              `json:"source"`
	WatchID      int64               `json:"watch_id,omitempty"`
	Observations int                 `json:"observations"`
	NotReturned  []LookupObservation `json:"not_returned,omitempty"`
	Changes      []Change            `json:"changes"`
}

// Changes derives transitions in receipt order. Late processing naturally
// repairs both neighboring transitions without rewriting immutable history.
// A missing app gives no evidence of a change to any individual field.
func Changes(ctx context.Context, pool *pgxpool.Pool, trackID int64, country, locale string, watchID int64, field string) (History, error) {
	q, err := (apple.LookupQuery{IDs: []int64{trackID}, Country: country, Locale: locale}).Resolve()
	if err != nil {
		return History{}, err
	}
	if watchID < 0 {
		return History{}, errors.New("watch ID must be positive")
	}
	h := History{TrackID: trackID, Country: q.Country, Locale: q.Locale, Source: "lookup", WatchID: watchID, Changes: []Change{}}
	predicate := "source='lookup'"
	args := []any{trackID, q.Country, q.Locale}
	if watchID != 0 {
		h.Source = "search"
		// Either a historical ID or the current ID addresses the same
		// series. Combine observations before computing adjacent versions.
		predicate = `watch_id IN (
			SELECT id FROM search_watches WHERE coalesce(alias_of,id)=(
				SELECT coalesce(alias_of,id) FROM search_watches WHERE id=$4
			)
		)`
		args = append(args, watchID)
	}
	if field != "" && !strings.HasPrefix(field, "/") {
		field = "/" + escapeKey.Replace(field)
	}
	// Fetch only changed documents. Equal observations still move the last
	// confirmed timestamp forward and narrow the next change's time window.
	rows, err := pool.Query(ctx, `
		WITH series AS (
			SELECT attempt_id,received_at,version_id,
			       lag(version_id) OVER (ORDER BY received_at,attempt_id) AS prior
			FROM app_observations WHERE track_id=$1 AND country=$2 AND locale=$3 AND `+predicate+`
		)
		SELECT s.attempt_id,s.received_at,s.version_id IS NOT NULL,v.metadata
		FROM series s LEFT JOIN app_versions v ON v.id=s.version_id AND s.version_id IS DISTINCT FROM s.prior
		ORDER BY s.received_at,s.attempt_id`, args...)
	if err != nil {
		return h, err
	}
	defer rows.Close()
	var last LookupObservation
	var previous map[string]any
	for rows.Next() {
		var current LookupObservation
		var body []byte
		if err = rows.Scan(&current.AttemptID, &current.ReceivedAt, &current.Returned, &body); err != nil {
			return h, err
		}
		h.Observations++
		if !current.Returned {
			h.NotReturned = append(h.NotReturned, current)
			continue
		}
		if body != nil {
			fields, err := fieldValues(body, field)
			if err != nil {
				return h, err
			}
			if previous != nil {
				h.compare(last, current, previous, fields)
			}
			previous = fields
		}
		last = current
	}
	return h, rows.Err()
}

// JSON Pointer escapes preserve field names containing / or ~. Arrays are
// ordered field values. An empty object is observable in its own right.
var escapeKey = strings.NewReplacer("~", "~0", "/", "~1")

func fieldValues(raw []byte, filter string) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	fields := make(map[string]any)
	var visit func([]byte, map[string]any)
	visit = func(path []byte, object map[string]any) {
		for key, value := range object {
			next := append(append(path, '/'), escapeKey.Replace(key)...)
			if nested, ok := value.(map[string]any); ok && len(nested) > 0 {
				visit(next, nested)
				continue
			}
			leaf := string(next)
			if filter == "" || leaf == filter || strings.HasPrefix(leaf, filter+"/") {
				fields[leaf] = value
			}
		}
	}
	visit(nil, root)
	return fields, nil
}

func (h *History) compare(last, current LookupObservation, previous, fields map[string]any) {
	keys := slices.Collect(maps.Keys(previous))
	for key := range fields {
		if _, found := previous[key]; !found {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	for _, key := range keys {
		a, was := previous[key]
		b, is := fields[key]
		if was == is && sameValue(a, b) {
			continue
		}
		h.Changes = append(h.Changes, Change{
			Field: key, PreviousAttemptID: last.AttemptID, AttemptID: current.AttemptID,
			PreviousAt: last.ReceivedAt, ObservedAt: current.ReceivedAt,
			Before: FieldValue{Present: was, Value: a}, After: FieldValue{Present: is, Value: b},
		})
	}
}

func sameValue(a, b any) bool {
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, sameValue)
	case map[string]any:
		y, ok := b.(map[string]any)
		return ok && maps.EqualFunc(x, y, sameValue)
	case json.Number:
		// Compare 1 and 1.00 as equal without rounding IDs through float64.
		y, ok := b.(json.Number)
		if !ok || x == y {
			return ok
		}
		p, ok1 := new(big.Rat).SetString(string(x))
		q, ok2 := new(big.Rat).SetString(string(y))
		return ok1 && ok2 && p.Cmp(q) == 0
	default:
		return a == b
	}
}
