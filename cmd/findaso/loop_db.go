package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"findaso/internal/search"
	"github.com/jackc/pgx/v5/pgxpool"
)

func loopDBCommand(ctx context.Context, pool *pgxpool.Pool, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected loop enable, disable, sync, step or status")
	}
	fs := flag.NewFlagSet("loop "+args[0], flag.ContinueOnError)
	var country, locale string
	var pages, batch, limit int
	var after int64
	switch args[0] {
	case "enable", "disable":
	case "sync":
		fs.IntVar(&pages, "pages", 20, "maximum pages of 500 source rows")
	case "step", "status":
		fs.StringVar(&country, "country", "", "storefront")
		fs.StringVar(&locale, "locale", "", "storefront locale")
		if args[0] == "step" {
			fs.IntVar(&pages, "pages", 10, "maximum committed steps")
			fs.IntVar(&batch, "batch", 100, "maximum items per step")
		} else {
			fs.IntVar(&limit, "limit", 0, "show up to 100 candidates")
			fs.Int64Var(&after, "after", 0, "last candidate ID")
		}
	default:
		return errors.New("expected loop preview, enable, disable, sync, step or status")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected loop arguments")
	}
	var value any
	var err error
	switch args[0] {
	case "enable", "disable":
		value, err = new(search.Service).GlobalSwitch(ctx, pool, args[0] == "enable", nil)
	case "sync":
		value, err = search.SyncLoop(ctx, pool, pages)
	case "step":
		value, err = search.AdvanceLoop(ctx, pool, country, locale, pages, batch)
	case "status":
		value, err = search.ReadLoop(ctx, pool, country, locale, after, limit)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(value)
}
