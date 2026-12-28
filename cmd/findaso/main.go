// Command findaso runs the scheduler and workers or a single local CLI command.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"findaso/internal/apple"
	"findaso/internal/apple/locales"
	"findaso/internal/archive"
	"findaso/internal/mcp"
	"findaso/internal/search"
	"findaso/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

const usage = `FindASO | App Store keyword monitoring
  search  --term "fatura takip" --country TR [--locale tr] [--wait 45s] [--lookup]
  track   --term "pdf scanner" --country US [--every 24h] [--locale en-US] [--lookup]
  locales [COUNTRY]                    Apple storefront languages
  list                                 watches and last run
  jobs [--state pending|failed|cancelled|all] [--kind search|lookup] [--limit 50] [--offset 0]
  cancel search|lookup RUN_ID          cancel one waiting measurement or Lookup batch
  retry search|lookup RUN_ID           retry one failed or invalid measurement
  refresh WATCH_ID                     get stored results or queue if due
  pause WATCH_ID | resume WATCH_ID     control future measurements
  history WATCH_ID [N]                 last N runs with attempts (default 20)
  results RUN_ID                       all stored ranks
  ranks TRACK_ID [N]                   sightings by Apple trackId
  apps add TRACK_ID[,TRACK_ID...]      track one or more apps locally
  apps list                            list active tracked apps
  apps remove TRACK_ID                 stop tracking without deleting history
  apps rankings TRACK_ID               keyword rankings from stored searches
  discover preview --app TRACK_ID --country US [--locale en-US] [--limit 10 | --unlimited]
  discover history --app TRACK_ID --country US [--locale en-US] [--limit 10] [--offset 0]
  discover disable --app TRACK_ID --country US [--locale en-US]
  discover list --app TRACK_ID         plans for one app
  loop enable|disable                  resume or pause global automatic Search
  loop sync [--pages 20]               index a bounded part of local history
  loop step --country BR [--locale pt-BR] [--pages 10] [--batch 100]
  loop status --country BR [--locale pt-BR] [--limit 0..100] [--after ID]
  loop preview [--cursor TOKEN]        offline keyword batch from JSON on stdin
  ads preview --country US --month YYYY-MM [--genre BUSINESS] [--term TERM] [--limit 5] [--offset 0]
  ads popularity --account AD_ACCOUNT_ID --country US --month YYYY-MM [same filters, token on stdin]
  ads keywords --app APP_ID --country BR (--term TERM... | --watched) [session cookie on stdin]
  ads list | ads results ADS_RUN_ID | ads replay ADS_RUN_ID
  replay RUN_ID                        process or verify only from the archive
  lookup TRACK_ID --country AT [--locale de-DE] [--wait 45s]
  lookup-track TRACK_ID --country AT [--locale de-DE]    daily detail tracking
  lookup-pause TRACK_ID --country AT [--locale de-DE]    pause daily tracking
  app TRACK_ID --country AT [--locale de-DE]              local details
  changes TRACK_ID --country AT [--locale de-DE] [--field price] [--watch WATCH_ID]
  lookup-search RUN_ID                 queue details for a stored search
  lookup-results LOOKUP_RUN_ID         attempts and outcome per app
  lookup-replay LOOKUP_RUN_ID          process stored Lookup bytes only
  raw ATTEMPT_ID                       original response body to stdout
  status                               service and collection counters
  mcp                                  local Claude/Codex stdio server
  run | migrate | health               service commands`

// Set only by the Darwin build. Other platforms have no desktop commands.
var desktopCommand func(context.Context, string) error

func main() {
	// Honor existing launch scripts, with explicit FindASO settings taking priority.
	for _, key := range []string{"HTTP_ADDR", "PASSWORD_FILE", "CLIENT_PASSWORD_FILE", "DISK_REPORT"} {
		if _, set := os.LookupEnv("FINDASO_" + key); !set {
			if old, ok := os.LookupEnv("OPENASO_" + key); ok {
				os.Setenv("FINDASO_"+key, old)
			}
		}
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "findaso:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	cmd, args := args[0], args[1:]
	if desktopCommand != nil && len(args) == 0 && (cmd == "desktop" || cmd == "desktop-mcp" || cmd == "desktop-postmaster") {
		return desktopCommand(ctx, cmd)
	}
	if cmd == "loop" && (len(args) == 0 || args[0] == "preview") {
		return loopCommand(ctx, args, os.Stdin, out)
	}
	if cmd == "locales" {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if len(args) == 0 {
			return encoder.Encode(locales.All())
		}
		if len(args) != 1 {
			return errors.New("usage: locales [COUNTRY]")
		}
		sf, err := apple.Storefront(args[0])
		if err != nil {
			return err
		}
		return encoder.Encode(sf)
	}
	if cmd != "run" && cmd != "mcp" {
		c, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		ctx = c
	}
	cfg, err := pgxpool.ParseConfig("")
	if err != nil {
		return err
	}
	cfg.MaxConns = 3
	if cmd == "run" {
		cfg.MaxConns = 10
	}
	if file := os.Getenv("FINDASO_PASSWORD_FILE"); file != "" {
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		cfg.ConnConfig.Password = strings.TrimSpace(string(content))
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	switch cmd {
	case "migrate":
		secret, err := os.ReadFile(os.Getenv("FINDASO_CLIENT_PASSWORD_FILE"))
		if err != nil {
			return fmt.Errorf("read app credentials: %w", err)
		}
		return migrations.Apply(ctx, pool, strings.TrimSpace(string(secret)))
	case "health":
		var ready bool
		if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM apple_budget WHERE id=1)").Scan(&ready); err != nil {
			return err
		}
		if !ready {
			return errors.New("missing rate configuration")
		}
		return panelHealth(ctx)
	case "loop":
		return loopDBCommand(ctx, pool, args, out)
	case "jobs":
		return listJobs(ctx, pool, args, out)
	case "apps":
		return appsCommand(ctx, pool, args, out)
	case "list":
		return search.List(ctx, pool, out)
	case "status":
		return search.Status(ctx, pool, out)
	}
	client := apple.NewClient()
	s, err := search.New(pool, client)
	if err != nil {
		return err
	}
	switch cmd {
	case "discover":
		return discoveryCommand(ctx, s, args, out)
	case "ads":
		if len(args) > 0 && args[0] == "keywords" {
			targets := func(ctx context.Context, country string, maxAge time.Duration, limit int) ([]string, error) {
				return search.KeywordTargets(ctx, pool, country, maxAge, limit)
			}
			return adsKeywords(ctx, s.Ads, client, targets, args[1:], os.Stdin, out)
		}
		return adsCommand(ctx, s.Ads, client, args, os.Stdin, out)
	case "cancel", "retry":
		return controlJob(ctx, s, cmd, args, out)
	case "mcp":
		if len(args) != 0 {
			return errors.New("mcp takes no arguments")
		}
		s.SetAIKey([]byte(cfg.ConnConfig.Password))
		s.Ads.SetSessionKey([]byte(cfg.ConnConfig.Password))
		return mcp.Run(ctx, pool, s)
	case "run":
		slog.Info("starting FindASO")
		// The database credential lives outside the database, so a dump
		// alone cannot open the saved Apple Ads session.
		configureWorkers(s, client, cfg.ConnConfig.Password)
		return serve(ctx, pool, s)
	case "lookup", "lookup-track", "lookup-pause", "app", "changes", "lookup-search", "lookup-results", "lookup-replay":
		return catalogCommand(ctx, pool, s, cmd, args, out)
	case "search", "track":
		q, opts, wait, err := options(cmd, args)
		if err != nil {
			return err
		}
		t, err := s.Start(ctx, q, opts)
		if err != nil {
			return err
		}
		if wait > 0 {
			waitCtx, cancel := context.WithTimeout(ctx, wait)
			defer cancel()
			state, err := s.Wait(waitCtx, t.RunID)
			if err != nil {
				return fmt.Errorf("watch %d run %d: %w (read with results %d)", t.WatchID, t.RunID, err, t.RunID)
			}
			if t.Source == "queued" {
				t.Source = "worker"
			}
			if err = search.TicketResults(ctx, pool, out, t); err != nil {
				return err
			}
			if state != "done" {
				return fmt.Errorf("run %d is %s", t.RunID, state)
			}
			return nil
		}
		return json.NewEncoder(out).Encode(t)
	}
	id, n, err := parseIDs(cmd, args)
	if err != nil {
		return err
	}
	switch cmd {
	case "results":
		return search.Results(ctx, pool, out, id)
	case "refresh":
		t, err := s.Refresh(ctx, id)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(t)
	case "resume", "pause":
		if err = s.SetActive(ctx, id, cmd == "resume"); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"watch_id": id, "active": cmd == "resume"})
	case "history":
		return search.History(ctx, pool, out, id, n)
	case "ranks":
		return search.Ranks(ctx, pool, out, id, n)
	case "replay":
		if err = s.Process(ctx, id); err != nil {
			return err
		}
		return search.Results(ctx, pool, out, id)
	case "raw":
		r, err := archive.Load(ctx, pool, id)
		if err != nil {
			return err
		}
		_, err = out.Write(r.Body)
		return err
	default:
		return errors.New(usage)
	}
}

func options(cmd string, args []string) (q apple.Query, opts search.Options, wait time.Duration, err error) {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.StringVar(&q.Term, "term", "", "keyword in its original language")
	fs.StringVar(&q.Country, "country", "", "storefront code, e.g. AT or AUT")
	fs.StringVar(&q.Locale, "locale", "", "App Store Connect locale, defaults to the storefront default")
	fs.StringVar(&q.Language, "lang", "", "legacy locale alias, e.g. en_us or ja_jp")
	fs.BoolVar(&opts.Lookup, "lookup", false, "queue app details for all results, including future measurements with track")
	if cmd == "track" {
		fs.DurationVar(&opts.Every, "every", search.MinInterval, "refresh interval, 24h to 8760h")
	} else {
		wait = 45 * time.Second
	}
	fs.DurationVar(&wait, "wait", wait, "wait for results, 0 for async, up to 2m")
	err = fs.Parse(args)
	if err == nil && q.Language != "" && q.Locale != "" {
		err = errors.New("choose either --lang or --locale")
	}
	if err == nil && cmd == "track" && opts.Every < search.MinInterval {
		err = errors.New("minimum tracking interval is 24h")
	}
	if err == nil && (fs.NArg() != 0 || wait < 0 || wait > 2*time.Minute || (cmd == "track" && opts.Every <= 0)) {
		err = errors.New(usage)
	}
	return
}

func parseIDs(cmd string, args []string) (int64, int, error) {
	if len(args) == 0 || len(args) > 2 || (len(args) == 2 && cmd != "history" && cmd != "ranks") {
		return 0, 0, errors.New(usage)
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		return 0, 0, errors.New("expected a positive numeric ID")
	}
	n := 20
	if len(args) == 2 {
		n, err = strconv.Atoi(args[1])
		if err != nil || n < 1 || n > 1000 {
			return 0, 0, errors.New("expected a count between 1 and 1000")
		}
	}
	return id, n, nil
}
