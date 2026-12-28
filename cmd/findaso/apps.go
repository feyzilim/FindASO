package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/catalog"
	"findaso/internal/search"
)

func parseApps(args []string) ([]int64, error) {
	if len(args) == 1 && args[0] == "list" {
		return nil, nil
	}
	if len(args) != 2 || (args[0] != "add" && args[0] != "remove" && args[0] != "rankings") {
		return nil, errors.New("usage: apps add TRACK_ID[,TRACK_ID...] | list | remove TRACK_ID | rankings TRACK_ID")
	}
	parts := strings.Split(args[1], ",")
	if len(parts) > 1 && args[0] != "add" {
		return nil, errors.New("only apps add accepts multiple IDs")
	}
	ids := make([]int64, len(parts))
	for i, part := range parts {
		id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 63)
		if err != nil || id == 0 {
			return nil, errors.New("expected a positive numeric Apple track ID")
		}
		ids[i] = int64(id)
	}
	return ids, nil
}

func appsCommand(ctx context.Context, pool *pgxpool.Pool, args []string, out io.Writer) error {
	ids, err := parseApps(args)
	if err != nil {
		return err
	}
	var result any
	switch args[0] {
	case "add":
		result, err = catalog.TrackApps(ctx, pool, ids)
	case "list":
		result, err = catalog.TrackedApps(ctx, pool)
	case "remove":
		result, err = catalog.UntrackApp(ctx, pool, ids[0])
	case "rankings":
		return search.TrackedRankings(ctx, pool, out, ids[0])
	}
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}
