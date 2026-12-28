package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/catalog"
	"findaso/internal/search"
)

type appOptions struct {
	q       apple.LookupQuery
	wait    time.Duration
	field   string
	watchID int64
}

func parseAppOptions(cmd string, args []string) (appOptions, error) {
	var o appOptions
	if len(args) == 0 {
		return o, errors.New(usage)
	}
	id, _, err := parseIDs(cmd, args[:1])
	if err != nil {
		return o, err
	}
	o.q.IDs = []int64{id}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.StringVar(&o.q.Country, "country", "", "Apple storefront")
	fs.StringVar(&o.q.Locale, "locale", "", "storefront locale")
	if cmd == "lookup" {
		fs.DurationVar(&o.wait, "wait", 45*time.Second, "0 for async, up to 2m")
	}
	if cmd == "changes" {
		fs.Int64Var(&o.watchID, "watch", 0, "show this Search watch instead of Lookup")
		fs.StringVar(&o.field, "field", "", "field name or JSON Pointer")
	}
	if err = fs.Parse(args[1:]); err != nil {
		return o, err
	}
	if fs.NArg() != 0 || o.wait < 0 || o.wait > 2*time.Minute || o.watchID < 0 {
		return o, errors.New(usage)
	}
	_, err = o.q.Resolve()
	return o, err
}

func catalogCommand(ctx context.Context, pool *pgxpool.Pool, s *search.Service, cmd string, args []string, out io.Writer) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	printResult := func(v any, err error) error {
		if err != nil {
			return err
		}
		return enc.Encode(v)
	}
	switch cmd {
	case "lookup-search", "lookup-results", "lookup-replay":
		id, _, err := parseIDs(cmd, args)
		if err != nil {
			return err
		}
		if cmd == "lookup-search" {
			return printResult(s.LookupSearch(ctx, id))
		}
		if cmd == "lookup-replay" {
			if err = s.Catalog.Process(ctx, id); err != nil {
				return err
			}
		}
		return printResult(catalog.Run(ctx, pool, id))
	}
	o, err := parseAppOptions(cmd, args)
	if err != nil {
		return err
	}
	q := o.q
	id := q.IDs[0]
	switch cmd {
	case "app":
		return printResult(catalog.Detail(ctx, pool, id, q.Country, q.Locale))
	case "changes":
		return printResult(catalog.Changes(ctx, pool, id, q.Country, q.Locale, o.watchID, o.field))
	case "lookup-pause":
		if err = s.Catalog.Pause(ctx, q); err != nil {
			return err
		}
		return enc.Encode(map[string]any{"track_id": id, "active": false})
	}
	tickets, err := s.Catalog.Start(ctx, q, cmd == "lookup-track")
	if err != nil {
		return err
	}
	t := tickets[0]
	if o.wait == 0 {
		return enc.Encode(t)
	}
	waitCtx, cancel := context.WithTimeout(ctx, o.wait)
	defer cancel()
	state, err := s.Catalog.Wait(waitCtx, t.RunID)
	if err != nil {
		return fmt.Errorf("lookup-results %d: %w", t.RunID, err)
	}
	if state != "done" {
		return fmt.Errorf("lookup %d is %s (read with lookup-results %d)", t.RunID, state, t.RunID)
	}
	if t.Source == "queued" {
		t.Source = "worker"
	}
	detail, err := catalog.Detail(ctx, pool, id, q.Country, q.Locale)
	if err != nil {
		return err
	}
	return enc.Encode(struct {
		catalog.Ticket
		App catalog.AppDetail `json:"app"`
	}{t, detail})
}
