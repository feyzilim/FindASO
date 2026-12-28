package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"findaso/internal/ads"
	"findaso/internal/apple"
)

func adsOptions(cmd string, args []string) (apple.PopularityQuery, int64, error) {
	var q apple.PopularityQuery
	var account string
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if cmd == "popularity" {
		fs.StringVar(&account, "account", "", "Apple Ads ad account ID")
	}
	fs.StringVar(&q.Country, "country", "", "storefront")
	fs.StringVar(&q.Month, "month", "", "completed UTC month YYYY-MM")
	fs.StringVar(&q.Genre, "genre", "", "Apple Ads genre")
	fs.StringVar(&q.Term, "term", "", "one search term")
	limit := fs.String("limit", "5", "page size")
	offset := fs.String("offset", "0", "offset")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return q, 0, errors.New("expected --country and --month, plus --account for popularity (see findaso help)")
	}
	var emptyFilter bool
	fs.Visit(func(f *flag.Flag) {
		if (f.Name == "term" && q.Term == "") || (f.Name == "genre" && q.Genre == "") {
			emptyFilter = true
		}
	})
	if emptyFilter {
		return q, 0, errors.New("remove empty term or genre filters")
	}
	id, err := strconv.ParseUint(account, 10, 63)
	if cmd == "popularity" && (err != nil || id == 0) {
		return q, 0, errors.New("expected a positive decimal --account ID")
	}
	q.Limit, err = strconv.Atoi(*limit)
	if err != nil {
		return q, 0, errors.New("expected a decimal --limit")
	}
	q.Offset, err = strconv.Atoi(*offset)
	if err != nil {
		return q, 0, errors.New("expected a decimal --offset")
	}
	q, err = q.Resolve()
	return q, int64(id), err
}

// Never accept a token via flags, environment, job payloads or terminal input.
func adsToken(in io.Reader) (string, error) {
	return adsSecret(in, 16384, "access token")
}

func adsSecret(in io.Reader, limit int64, name string) (string, error) {
	if f, ok := in.(*os.File); ok {
		if info, err := f.Stat(); err != nil || (info.Mode()&os.ModeCharDevice) != 0 {
			return "", errors.New("pipe the Apple Ads " + name + " via stdin")
		}
	}
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || int64(len(raw)) > limit || len(strings.TrimSpace(string(raw))) == 0 {
		return "", errors.New("expected an Apple Ads " + name + " on stdin")
	}
	return strings.TrimSpace(string(raw)), nil
}

type termList []string

func (t *termList) String() string     { return "" }
func (t *termList) Set(v string) error { *t = append(*t, v); return nil }

type keywordOptions struct {
	query   apple.KeywordQuery
	watched bool
	maxAge  time.Duration
	batches int
}

func keywordFlags(args []string) (keywordOptions, error) {
	var o keywordOptions
	var terms termList
	fs := flag.NewFlagSet("keywords", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	app := fs.String("app", "", "App Store ID owned by the Apple Ads account")
	fs.StringVar(&o.query.Country, "country", "", "storefront")
	fs.Var(&terms, "term", "search term, repeatable")
	fs.BoolVar(&o.watched, "watched", false, "use watched terms of the country")
	fs.DurationVar(&o.maxAge, "max-age", 7*24*time.Hour, "skip watched terms answered more recently")
	fs.IntVar(&o.batches, "batches", 5, "most requests for --watched")
	usage := errors.New("usage: ads keywords --app APP_ID --country BR (--term TERM... | --watched [--max-age 168h] [--batches 5]), cookie on stdin")
	if fs.Parse(args) != nil || fs.NArg() != 0 || o.watched == (len(terms) > 0) {
		return o, usage
	}
	var unused bool
	fs.Visit(func(f *flag.Flag) { unused = unused || (!o.watched && (f.Name == "max-age" || f.Name == "batches")) })
	if unused {
		return o, usage
	}
	id, err := strconv.ParseUint(*app, 10, 63)
	if err != nil || id == 0 {
		return o, errors.New("expected a positive decimal --app ID")
	}
	o.query.App = int64(id)
	if o.maxAge < 0 || o.batches < 1 || o.batches > 20 {
		return o, errors.New("expected --max-age of zero or more and --batches from 1 to 20")
	}
	sf, err := apple.Storefront(o.query.Country)
	if err != nil {
		return o, errors.New("expected an Apple storefront country")
	}
	o.query.Country = sf.Country
	if !o.watched {
		o.query.Terms = terms
		if len(terms) > apple.MaxKeywordTerms {
			return o, errors.New("expected at most " + strconv.Itoa(apple.MaxKeywordTerms) + " --term values")
		}
		o.query, err = o.query.Resolve()
	}
	return o, err
}

type keywordTargets func(ctx context.Context, country string, maxAge time.Duration, limit int) ([]string, error)

// adsKeywords asks Apple Ads for the current score of chosen terms. Every
// request is explicit, archived and printed.
func adsKeywords(ctx context.Context, s *ads.Service, c ads.KeywordFetcher, targets keywordTargets, args []string, in io.Reader, out io.Writer) error {
	o, err := keywordFlags(args)
	if err != nil {
		return err
	}
	cookie, err := adsSecret(in, 32768, "web session cookie")
	if err != nil {
		return err
	}
	if err = apple.ValidateAdsCookie(cookie); err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if o.watched {
		o.query.Terms, err = targets(ctx, o.query.Country, o.maxAge, o.batches*apple.MaxKeywordTerms)
		if err != nil {
			return err
		}
		if len(o.query.Terms) == 0 {
			return enc.Encode(map[string]any{"country": o.query.Country, "requested": 0,
				"note": "no watched term needs a new answer"})
		}
		// A stable order lets a repeated command reuse the same archived batches.
		sort.Strings(o.query.Terms)
	}
	return s.FetchKeywordBatches(ctx, c, cookie, o.query, 2*time.Second, func(report json.RawMessage) error {
		return enc.Encode(report)
	})
}

func adsCommand(ctx context.Context, s *ads.Service, c ads.Fetcher, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected ads preview, popularity, keywords, list, results or replay")
	}
	cmd, args := args[0], args[1:]
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	var t ads.Ticket
	switch cmd {
	case "preview", "popularity":
		q, account, err := adsOptions(cmd, args)
		if err != nil {
			return err
		}
		if cmd == "preview" {
			body, err := q.Body()
			if err != nil {
				return err
			}
			return enc.Encode(json.RawMessage(body))
		}
		token, err := adsToken(in)
		if err != nil {
			return err
		}
		t, err = s.Fetch(ctx, c, account, token, q)
		if err != nil {
			return err
		}
		if err = s.Finish(ctx, t.RunID); err != nil {
			return fmt.Errorf("ads run %d saved, check ads results %d: %w", t.RunID, t.RunID, err)
		}
	case "list":
		if len(args) != 0 {
			return errors.New("usage: ads list")
		}
		rows, err := s.List(ctx)
		if err != nil {
			return err
		}
		return enc.Encode(rows)
	case "results", "replay":
		id, _, err := parseIDs(cmd, args)
		if err != nil {
			return err
		}
		t = ads.Ticket{RunID: id, Reused: true}
		if cmd == "replay" {
			if err = s.Process(ctx, id); err != nil {
				return err
			}
		}
	default:
		return errors.New("expected ads preview, popularity, keywords, list, results or replay")
	}
	report, state, err := s.Report(ctx, t)
	if err != nil {
		return err
	}
	if err = enc.Encode(report); err != nil {
		return err
	}
	if cmd != "results" && state != "done" {
		return fmt.Errorf("ads run %d is %s", t.RunID, state)
	}
	return nil
}
