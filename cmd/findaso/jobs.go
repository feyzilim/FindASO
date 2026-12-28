package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/jobs"
	"findaso/internal/search"
)

func listOptions(args []string) (jobs.ListOptions, error) {
	var o jobs.ListOptions
	fs := flag.NewFlagSet("jobs", flag.ContinueOnError)
	fs.StringVar(&o.State, "state", "pending", "pending, failed, cancelled or all")
	fs.StringVar(&o.Kind, "kind", "all", "search, lookup or all")
	fs.IntVar(&o.Limit, "limit", 50, "number of jobs (1 to 200)")
	fs.IntVar(&o.Offset, "offset", 0, "number of jobs to skip")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() != 0 || o.Limit < 1 || o.Limit > 200 || o.Offset < 0 {
		return o, errors.New("usage: jobs [--state pending|failed|cancelled|all] [--kind search|lookup] [--limit 1..200] [--offset N]")
	}
	return o, nil
}

func listJobs(ctx context.Context, pool *pgxpool.Pool, args []string, out io.Writer) error {
	opts, err := listOptions(args)
	if err != nil {
		return err
	}
	rows, err := jobs.List(ctx, pool, opts)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(rows)
}

func jobTarget(cmd string, args []string) (string, int64, error) {
	if len(args) != 2 || (args[0] != "search" && args[0] != "lookup") {
		return "", 0, fmt.Errorf("usage: %s search|lookup RUN_ID (see jobs)", cmd)
	}
	id, _, err := parseIDs(cmd, args[1:])
	return args[0], id, err
}

func controlJob(ctx context.Context, s *search.Service, cmd string, args []string, out io.Writer) error {
	kind, id, err := jobTarget(cmd, args)
	if err != nil {
		return err
	}
	cancel, retry := s.Cancel, s.Retry
	if kind == "lookup" {
		if s.Catalog == nil {
			return errors.New("lookup is not configured")
		}
		cancel, retry = s.Catalog.Cancel, s.Catalog.Retry
	}
	var result jobs.Result
	switch cmd {
	case "cancel":
		result, err = cancel(ctx, id)
	case "retry":
		result, err = retry(ctx, id)
	default:
		return errors.New("expected cancel or retry")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s run %d not found", kind, id)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
