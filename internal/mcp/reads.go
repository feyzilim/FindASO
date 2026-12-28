package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"findaso/internal/ads"
	"findaso/internal/apple/locales"
	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"findaso/internal/search"
	"github.com/jackc/pgx/v5"
)

func (a *adapter) status(ctx context.Context) (object, error) {
	var buf bytes.Buffer
	if e := search.Status(ctx, a.pool, &buf); e != nil {
		return nil, e
	}
	var out object
	if e := json.Unmarshal(buf.Bytes(), &out); e != nil {
		return nil, e
	}
	switch out["storage"] {
	case "ok", "not configured", "stale database disk report", "less than 1 GiB free on PostgreSQL volume":
	default:
		out["storage"] = "unavailable"
	}
	ai, e := a.s.AISettings(ctx)
	if e != nil {
		return nil, e
	}
	session, e := a.s.Ads.SessionStatus(ctx)
	if e != nil {
		return nil, e
	}
	out["openrouter"] = ai
	out["ads_session"] = session.State
	out["ads_session_health"] = session.Health
	out["ads_session_failures"] = session.Failures
	if workers := a.s.WorkerStatus(); workers.RiverStarted != nil {
		out["workers"] = workers
		return out, nil
	}
	out["workers"] = "unknown"
	_, port, e := net.SplitHostPort(os.Getenv("FINDASO_HTTP_ADDR"))
	if e == nil {
		if _, e = strconv.ParseUint(port, 10, 16); e != nil {
			return out, nil
		}
		client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, e := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+port+"/api/v1/status", nil)
		if e != nil {
			return out, nil
		}
		res, e := client.Do(req)
		if e == nil {
			defer res.Body.Close()
			var data struct {
				Live    bool
				Workers search.WorkerStatus
			}
			if res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&data) == nil && data.Live {
				out["workers"] = data.Workers
			}
		}
	}
	return out, nil
}

func (x args) page(v any, total int) (object, error) {
	var rows []json.RawMessage
	if e := json.Unmarshal([]byte(encode(v)), &rows); e != nil {
		return nil, e
	}
	if total < 0 {
		total = len(rows)
		rows = rows[min(x.Offset, total):]
	}
	rows = rows[:min(x.Size, len(rows))]
	if rows == nil {
		rows = []json.RawMessage{}
	}
	out := object{"items": rows, "total": total}
	if x.Offset+len(rows) < total && len(rows) > 0 {
		out["next_cursor"] = strconv.Itoa(x.Offset + len(rows))
	}
	return out, nil
}
func matches(v string, q string) bool {
	return strings.Contains(strings.ToLower(v), strings.ToLower(q))
}
func (a *adapter) query(ctx context.Context, name string, x args) (any, error) {
	p, s := a.pool, a.s
	d := x.discovery()
	m := x.Market
	var b bytes.Buffer
	f := x.Filters
	k := search.KeywordFilters{TrackID: f.App, Rank: f.Rank, Popularity: f.Popularity, Difficulty: f.Difficulty, Discovery: f.Discovery}
	if !k.Valid(name == "discovery_status") {
		return nil, invalid
	}
	switch name {
	case "system_status":
		return a.status(ctx)
	case "markets":
		var rows []locales.Storefront
		for _, sf := range locales.All() {
			if (x.Country == "" || sf.Country == x.Country) && matches(encode(sf), x.Q) {
				rows = append(rows, sf)
			}
		}
		return x.page(rows, -1)
	case "apps":
		if e := search.Dashboard(ctx, p, &b); e != nil {
			return nil, e
		}
		var list struct{ Apps []object }
		if e := json.Unmarshal(b.Bytes(), &list); e != nil {
			return nil, e
		}
		var rows []object
		for _, v := range list.Apps {
			if (x.App == 0 || v["track_id"] == float64(x.App)) && matches(encode(v["name"]), x.Q) {
				v["active"] = true
				rows = append(rows, v)
			}
		}
		return x.page(rows, -1)
	case "app_history", "discovery_context":
		switch x.View {
		case "detail", "metadata":
			return catalog.Detail(ctx, p, x.App, m.Country, m.Locale)
		case "changes":
			h, e := catalog.Changes(ctx, p, x.App, m.Country, m.Locale, 0, x.Field)
			if e != nil {
				return nil, e
			}
			out, e := x.page(h.Changes, -1)
			if e != nil {
				return nil, e
			}
			out["observations"] = h.Observations
			out["not_returned_count"] = len(h.NotReturned)
			return out, nil
		case "candidates":
			d.Limit = 0
			preview, e := s.PreviewWithAI(ctx, d, true)
			if e != nil {
				return nil, e
			}
			return x.page(preview.Candidates, -1)
		}
		fallthrough
	case "validate_candidates":
		var c search.CandidateCheck
		e := pgx.BeginTxFunc(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error { var e error; c, e = d.Candidates(ctx, tx, x.Terms, false); return e })
		if e != nil {
			return nil, e
		}
		if name == "validate_candidates" {
			return c, nil
		}
		return x.page(c.Known, -1)
	case "keywords":
		v, e := search.ListWatches(ctx, p, search.WatchQuery{View: x.View, Source: f.Source, Country: f.Market.Country, Locale: f.Market.Locale, Text: f.Q, Sort: f.Sort, Limit: x.Size, Offset: x.Offset, Filters: k})
		if e != nil {
			return nil, e
		}
		return x.page(v.Items, int(v.Total))
	case "app_rankings":
		switch x.View {
		case "first_seen":
			k.TrackID = x.App
			v, e := search.FilteredFirstSeen(ctx, p, x.Size, x.Offset, "", k)
			if e != nil {
				return nil, e
			}
			return x.page(v.Items, int(v.Total))
		case "history":
			if e := search.FilteredRanks(ctx, p, &b, x.App, x.Size+1, search.RankQuery{Country: f.Market.Country, Locale: f.Market.Locale, Text: f.Q, Filters: k, Offset: x.Offset}); e != nil {
				return nil, e
			}
			return x.window(b.Bytes())
		default:
			if e := search.TrackedRankings(ctx, p, &b, x.App); e != nil {
				return nil, e
			}
			var rows []object
			if e := json.Unmarshal(b.Bytes(), &rows); e != nil {
				return nil, e
			}
			selected := rows[:0]
			for _, v := range rows {
				if f.Market.Country != "" && (v["country"] != f.Market.Country || v["locale"] != f.Market.Locale) {
					continue
				}
				if matches(encode(v["term"]), f.Q) && within(v["position"], k.Rank) && within(v["popularity_score"], k.Popularity) && within(v["difficulty_score"], k.Difficulty) {
					selected = append(selected, v)
				}
			}
			return x.page(selected, -1)
		}
	case "keyword_history":
		var v object
		if x.Watch != 0 {
			if e := search.HistoryPage(ctx, p, &b, x.Watch, x.Size+1, x.Offset); e != nil {
				return nil, e
			}
			if e := json.Unmarshal(b.Bytes(), &v); e != nil {
				return nil, e
			}
			rows, _ := v["runs"].([]any)
			for _, r := range rows {
				if item, ok := r.(object); ok {
					delete(item, "error_message")
					delete(item, "attempts")
				}
			}
			return x.window([]byte(encode(rows)))
		}
		if e := search.Results(ctx, p, &b, x.Run); e != nil {
			return nil, e
		}
		if e := json.Unmarshal(b.Bytes(), &v); e != nil {
			return nil, e
		}
		rows, _ := v["results"].([]any)
		if x.App != 0 {
			selected := rows[:0]
			for _, r := range rows {
				if r.(object)["track_id"] == float64(x.App) {
					selected = append(selected, r)
				}
			}
			rows = selected
		}
		delete(v, "results")
		delete(v, "error_message")
		delete(v, "difficulty")
		out, e := x.page(rows, -1)
		if e != nil {
			return nil, e
		}
		out["measurement"] = v
		return out, nil
	case "discoveries":
		var e error
		if x.View == "results" {
			e = s.DiscoveryResults(ctx, x.DiscoveryID, x.Offset, x.Size, "", search.KeywordFilters{}, &b)
		} else {
			e = s.Discoveries(ctx, x.DiscoveryID, x.Offset, x.Size, &b)
		}
		if e != nil {
			return nil, e
		}
		var page search.WatchPage
		if e = json.Unmarshal(b.Bytes(), &page); e != nil {
			return nil, e
		}
		return x.page(page.Items, int(page.Total))
	case "discovery_status":
		switch x.View {
		case "ai":
			return d.AIHistory(ctx, p, 0)
		case "plans":
			if e := s.DiscoveryList(ctx, x.App, &b); e != nil {
				return nil, e
			}
			var list []object
			if e := json.Unmarshal(b.Bytes(), &list); e != nil {
				return nil, e
			}
			rows := list[:0]
			for _, v := range list {
				if m.Country == "" || v["country"] == m.Country && v["locale"] == m.Locale {
					rows = append(rows, v)
				}
			}
			return x.page(rows, -1)
		default:
			d.Limit = x.Size
			if e := s.NumberedDiscoveryHistory(ctx, d, x.Offset, 0, f.Sort, k, &b); e != nil {
				return nil, e
			}
			var v search.WatchPage
			if e := json.Unmarshal(b.Bytes(), &v); e != nil {
				return nil, e
			}
			return x.page(v.Items, int(v.Total))
		}
	case "loop_status":
		if m.Country == "" {
			return search.LoopSettings(ctx, p)
		}
		return search.LoopProgress(ctx, p, m.Country, m.Locale)
	case "popularity":
		if x.Ads == 0 {
			rows, e := search.Popularity(ctx, p, x.Country, x.Terms)
			if e != nil {
				return nil, e
			}
			return x.page(rows, -1)
		}
		raw, _, e := s.Ads.Report(ctx, ads.Ticket{RunID: x.Ads, Reused: true})
		if e != nil {
			return nil, e
		}
		var v object
		if e = json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		out, e := x.page(v["rows"], -1)
		if e != nil {
			return nil, e
		}
		for _, key := range []string{"ads_run_id", "state", "received_at", "kind"} {
			out[key] = v[key]
		}
		return out, nil
	case "jobs":
		raw, e := jobs.Inspect(ctx, p, x.Kind, x.State, x.Run, x.Size+1, x.Offset)
		if e != nil {
			return nil, e
		}
		return x.window(raw)
	case "operation_status":
		return a.wait(ctx, x)
	}
	return nil, invalid
}

func within(v any, r search.MetricRange) bool {
	n, ok := v.(float64)
	if !ok {
		return r.Unknown || r.Min == nil && r.Max == nil
	}
	return !r.Unknown && (r.Min == nil || n >= float64(*r.Min)) && (r.Max == nil || n <= float64(*r.Max))
}
func (x args) window(raw []byte) (object, error) {
	var rows []json.RawMessage
	if e := json.Unmarshal(raw, &rows); e != nil {
		return nil, e
	}
	out := object{}
	if len(rows) > x.Size {
		out["next_cursor"] = strconv.Itoa(x.Offset + x.Size)
		rows = rows[:x.Size]
	}
	out["items"] = rows
	return out, nil
}
