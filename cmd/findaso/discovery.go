package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strconv"

	"findaso/internal/search"
)

type discoveryArgs struct {
	search.Discovery
	Offset int
}

func discoveryOptions(action string, args []string) (discoveryArgs, error) {
	var d discoveryArgs
	var unlimited bool
	fs := flag.NewFlagSet("discover", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	appErr := errors.New("expected exactly one --app with a positive decimal Apple track ID")
	fs.Func("app", "one Apple track ID", func(value string) error {
		id, err := strconv.ParseUint(value, 10, 63)
		if err != nil || id == 0 || d.TrackID != 0 {
			return appErr
		}
		d.TrackID = int64(id)
		return nil
	})
	if action != "list" {
		fs.StringVar(&d.Country, "country", "", "Apple storefront")
		fs.StringVar(&d.Locale, "locale", "", "storefront locale")
		d.Limit = 10
		if action != "disable" {
			fs.IntVar(&d.Limit, "limit", 10, "positive keyword count or history page size")
			if action == "history" {
				fs.IntVar(&d.Offset, "offset", 0, "skip this many history entries")
			} else {
				fs.BoolVar(&unlimited, "unlimited", false, "all eligible new candidates")
			}
		}
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return d, errors.New("invalid discovery options, use --app TRACK_ID exactly once (see findaso help)")
	}
	if d.TrackID == 0 {
		return d, appErr
	}
	if action != "list" && d.Country == "" {
		return d, errors.New("expected --country for discovery")
	}
	if action != "list" && (d.Limit < 1 || d.Limit > search.MaxDiscoveryLimit || d.Offset < 0 || (action == "history" && d.Limit > search.MaxHistoryPage)) {
		return d, errors.New("invalid discovery limit or offset")
	}
	if unlimited {
		given := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "limit" {
				given = true
			}
		})
		if given {
			return d, errors.New("choose --limit or --unlimited, not both")
		}
		d.Limit = 0
	}
	return d, nil
}

func discoveryCommand(ctx context.Context, s *search.Service, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected discover preview, once, enable, disable, history or list")
	}
	action := args[0]
	d, err := discoveryOptions(action, args[1:])
	if err != nil {
		return err
	}
	switch action {
	case "list":
		return s.DiscoveryList(ctx, d.TrackID, out)
	case "preview":
		p, err := s.PreviewDiscovery(ctx, d.Discovery)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(p)
	case "history":
		return s.DiscoveryHistoryPage(ctx, d.Discovery, d.Offset, 0, out)
	case "once", "enable":
		return errors.New("use continuous discovery via /api/v1/discoveries")
	case "disable":
		if err := s.ConfigureDiscovery(ctx, action, d.Discovery); err != nil {
			return err
		}
		return s.DiscoveryList(ctx, d.TrackID, out)
	default:
		return errors.New("expected discover preview, once, enable, disable, history or list")
	}
}
