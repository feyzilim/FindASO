package search

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

// Store synthetic responses in a deliberately different order than receipt.
// An empty string models a successful Lookup that omitted this ID.
func sampleLookup(t *testing.T, p *pgxpool.Pool, at time.Time, country, locale, fields string) int64 {
	t.Helper()
	ctx := t.Context()
	q, err := (apple.LookupQuery{IDs: []int64{91}, Country: country, Locale: locale}).Resolve()
	check(t, err)
	body := []byte(`{"resultCount":0,"results":[]}`)
	if fields != "" {
		body = []byte(fmt.Sprintf(`{"resultCount":1,"results":[{"trackId":91,"kind":"software",%s}]}`, fields))
	}
	var attemptID int64
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		var runID int64
		if err := tx.QueryRow(ctx, `INSERT INTO lookup_runs(country,locale,language,requested_locale,ids)
			VALUES($1,$2,$3,$2,$4) RETURNING id`, q.Country, q.Locale, q.Language, q.IDs).Scan(&runID); err != nil {
			return err
		}
		attemptID, err = archive.BeginLookup(ctx, tx, runID, q.URL())
		if err != nil {
			return err
		}
		return archive.Save(ctx, tx, attemptID, archive.Response{Status: 200, ReceivedAt: at, Body: body})
	}))
	for range 2 {
		check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			rec, err := archive.Load(ctx, tx, attemptID)
			if err != nil {
				return err
			}
			apps, err := apple.ParseLookup(rec.Body, q.IDs)
			if err != nil {
				return err
			}
			return catalog.Observe(ctx, tx, attemptID, q.Country, q.Locale, 0, q.IDs, apps)
		}))
	}
	return attemptID
}

func TestAppHistoryLateVersionAndMissingLookup(t *testing.T) {
	p, ctx := database(t), t.Context()
	base := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	const a = `"price":49.99,"releaseNotes":"first"`
	const b = `"price":29.99,"releaseNotes":"second"`
	if _, err := catalog.Detail(ctx, p, 91, "AT", ""); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("missing app: %v", err)
	}
	missing := sampleLookup(t, p, base.Add(4*time.Hour), "AT", "", "")
	d, err := catalog.Detail(ctx, p, 91, "AT", "")
	check(t, err)
	if d.Metadata != nil || d.LatestLookup == nil || d.LatestLookup.Returned || d.AttemptID != missing {
		t.Fatalf("missing app: %+v", d)
	}
	sampleLookup(t, p, base, "AT", "", a)
	last := sampleLookup(t, p, base.Add(3*time.Hour), "AT", "", a)
	equal := sampleLookup(t, p, base.Add(time.Hour), "AT", "", a)
	h, err := catalog.Changes(ctx, p, 91, "AT", "", 0, "price")
	check(t, err)
	if h.Observations != 4 || len(h.Changes) != 0 || len(h.NotReturned) != 1 {
		t.Fatal(h)
	}
	late := sampleLookup(t, p, base.Add(2*time.Hour), "AT", "", b)
	sampleLookup(t, p, base.Add(5*time.Hour), "AT", "en-GB", b)
	sampleLookup(t, p, base.Add(6*time.Hour), "DE", "de-DE", b)
	h, err = catalog.Changes(ctx, p, 91, "AUT", "de-DE", 0, "price")
	check(t, err)
	if h.Observations != 5 || len(h.Changes) != 2 || h.Changes[0].PreviousAttemptID != equal ||
		h.Changes[0].AttemptID != late || h.Changes[1].PreviousAttemptID != late || h.Changes[1].AttemptID != last ||
		h.Changes[0].Before.Value != json.Number("49.99") || h.Changes[1].Before.Value != json.Number("29.99") ||
		h.Changes[1].After.Value != json.Number("49.99") || !h.Changes[0].PreviousAt.Equal(base.Add(time.Hour)) {
		t.Fatal(h)
	}
	d, err = catalog.Detail(ctx, p, 91, "AT", "")
	check(t, err)
	if d.AttemptID != last || !d.Stale || d.LatestLookup.AttemptID != missing || d.LatestLookup.Returned {
		t.Fatal(d)
	}
	var n int
	check(t, p.QueryRow(ctx, "SELECT count(*) FROM app_versions").Scan(&n))
	if n != 2 {
		t.Fatal("expected only two distinct app documents", n)
	}
	for _, sql := range []string{"UPDATE app_versions SET track_id=1 WHERE false", "DELETE FROM app_observations WHERE false"} {
		if _, err = p.Exec(ctx, sql); err == nil {
			t.Fatalf("app role can change history: %s", sql)
		}
	}
}

func TestAppHistoryUnknownFieldsAndExactValues(t *testing.T) {
	p, ctx := database(t), t.Context()
	at := time.Now()
	for _, fields := range []string{
		`"future":{"a/b~":null},"urls":["A","B"],"large":9007199254740992,"price":1.00`,
		`"urls":["B","A"],"large":9007199254740993,"price":1`,
		`"urls":["B","A"],"large":9007199254740993,"price":1,"future":{"a/b~":""},"group":[{"rating":1.00}]`,
		`"urls":["B","A"],"large":9007199254740993,"price":1,"future":{"a/b~":0},"new":"\u0000","group":[{"rating":1}]`,
	} {
		sampleLookup(t, p, at, "US", "", fields)
	}
	h, err := catalog.Changes(ctx, p, 91, "US", "", 0, "/future/a~1b~0")
	check(t, err)
	c := h.Changes
	if len(c) != 3 || !c[0].Before.Present || c[0].Before.Value != nil || c[0].After.Present ||
		c[1].Before.Present || c[1].After.Value != "" || c[2].After.Value != json.Number("0") {
		t.Fatal(c)
	}
	all, err := catalog.Changes(ctx, p, 91, "US", "", 0, "")
	check(t, err)
	if len(all.Changes) != 7 || all.Changes[1].Field != "/large" || all.Changes[2].Field != "/urls" {
		t.Fatal(all)
	}
}

func TestAppHistorySeparatesSearchWatches(t *testing.T) {
	p, ctx := database(t), t.Context()
	svc, err := New(p, nil)
	check(t, err)
	var watch int64
	for i, term := range []string{"calendar", "notes"} {
		ticket, err := svc.Start(ctx, apple.Query{Term: term, Country: "AT"}, Options{})
		check(t, err)
		watch = ticket.WatchID
		check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			id, err := archive.Begin(ctx, tx, ticket.RunID, "https://itunes.apple.com/search")
			if err != nil {
				return err
			}
			body := []byte(fmt.Sprintf(`{"resultCount":2,"results":[{"trackId":91,"price":%d},{"trackId":91}]}`, i))
			if err = archive.Save(ctx, tx, id, archive.Response{Status: 200, Body: body}); err != nil {
				return err
			}
			apps, err := apple.Parse(body)
			if err != nil {
				return err
			}
			return catalog.Observe(ctx, tx, id, "AT", "de-DE", watch, nil, apps)
		}))
	}
	d, err := catalog.Detail(ctx, p, 91, "AT", "")
	check(t, err)
	if d.Source != "search" || d.WatchID != watch || d.LatestLookup != nil {
		t.Fatal(d)
	}
	h, err := catalog.Changes(ctx, p, 91, "AT", "", watch, "")
	check(t, err)
	if h.Observations != 1 || len(h.Changes) != 0 || h.Source != "search" {
		t.Fatal(h)
	}
	id := sampleLookup(t, p, time.Now().Add(-time.Hour), "AT", "", `"price":2`)
	d, err = catalog.Detail(ctx, p, 91, "AT", "")
	check(t, err)
	if d.Source != "lookup" || d.WatchID != 0 || d.AttemptID != id || !d.LatestLookup.Returned {
		t.Fatal(d)
	}
	h, err = catalog.Changes(ctx, p, 91, "AT", "", 0, "")
	check(t, err)
	if h.Observations != 1 || len(h.Changes) != 0 {
		t.Fatal(h)
	}
	err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		return catalog.Observe(ctx, tx, id, "AT", "de-DE", 0, []int64{91}, nil)
	})
	if err == nil {
		t.Fatal("replay changed a confirmed app to not returned")
	}
}
