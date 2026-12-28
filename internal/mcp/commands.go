package mcp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"findaso/internal/apple"
	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"findaso/internal/search"
	"github.com/jackc/pgx/v5"
)

func (x *args) check(name string, in object) error {
	m := x.Market.Country != ""
	for _, ids := range [][]int64{x.Watches, x.Apps} {
		slices.Sort(ids)
		if len(slices.Compact(slices.Clone(ids))) != len(ids) {
			return invalid
		}
	}
	if name != "validate_candidates" {
		seen := map[string]bool{}
		for _, term := range x.Terms {
			k := apple.KeywordKey(term)
			if k == "" || seen[k] {
				return invalid
			}
			seen[k] = true
		}
	}
	switch name {
	case "keyword_history":
		if (x.Watch == 0) == (x.Run == 0) || x.Watch != 0 && x.App != 0 {
			return invalid
		}
	case "app_history":
		if x.Field != "" && x.View != "changes" {
			return invalid
		}
	case "app_rankings":
		if x.View == "first_seen" && (x.Filters.Q != "" || x.Filters.Market.Country != "") {
			return invalid
		}
	case "popularity":
		if x.Ads == 0 && (x.Country == "" || len(x.Terms) == 0) || x.Ads != 0 && (x.Country != "" || len(x.Terms) > 0) {
			return invalid
		}
	case "operation_status":
		if (x.Request == "") == (x.Operation == "") {
			return invalid
		}
	case "jobs":
		if x.Run != 0 && x.Kind == "" {
			return invalid
		}
	case "search_batch":
		if x.Source == "agent" && x.App == 0 {
			return invalid
		}
	case "discovery_status":
		if x.View != "plans" && !m || x.View != "history" && in["filters"] != nil {
			return invalid
		}
	case "manage_watch":
		if x.Action == "start" {
			if !m || len(x.Terms) == 0 || len(x.Watches) > 0 || x.Hours != 0 || x.Lookup != nil {
				return invalid
			}
		} else if m || len(x.Terms) > 0 || len(x.Watches) == 0 || (x.Action == "update") != (x.Hours > 0 || x.Lookup != nil) {
			return invalid
		}
	case "manage_lookup":
		if x.Action == "track" || x.Action == "pause" {
			if !m || x.App == 0 || x.Run != 0 {
				return invalid
			}
		} else if m || x.App != 0 || x.Run == 0 {
			return invalid
		}
	case "discoveries":
		if x.View == "results" && x.DiscoveryID == 0 {
			return invalid
		}
	case "manage_discovery":
		if (x.StopID == 0) != (x.StopRevision == 0) || x.StopID != 0 && x.Action != "start" && x.Action != "resume" {
			return invalid
		}
		if x.Action == "start" {
			if x.DiscoveryID != 0 || x.Revision != 0 || x.AI && x.App == 0 {
				return invalid
			}
		} else if m || x.App != 0 || in["ai"] != nil || x.DiscoveryID == 0 || x.Revision == 0 {
			return invalid
		}
	case "manage_loop":
		if x.Enabled != (x.Target != "") || m != (x.Target == "market") || x.Expected.IsZero() {
			return invalid
		}
	case "manage_job":
		if x.Kind == "ads" && x.Action != "replay" {
			return invalid
		}
	}
	return nil
}

func (x args) summary(name string) object {
	p := object{}
	if x.Market.Country != "" {
		p["market"] = x.Market
	}
	if x.App != 0 {
		p["app_id"] = x.App
	}
	if x.Action != "" {
		p["action"] = x.Action
	}
	if x.Run != 0 {
		p["run_id"] = x.Run
	}
	if x.Kind != "" {
		p["kind"] = x.Kind
	}
	if len(x.Watches) > 0 {
		p["watch_ids"] = x.Watches
		p["count"] = len(x.Watches)
	}
	if len(x.Apps) > 0 {
		p["app_ids"] = x.Apps
		p["count"] = len(x.Apps)
	}
	if len(x.Terms) > 0 {
		p["terms"] = x.Terms
		p["count"] = len(x.Terms)
	}
	if x.Hours > 0 {
		p["every_hours"] = x.Hours
	}
	if x.Lookup != nil {
		p["lookup"] = *x.Lookup
	}
	if x.Source != "" {
		p["source"] = x.Source
	}
	if x.Purpose != "" {
		p["purpose"] = x.Purpose
	}
	if name == "manage_discovery" {
		if x.Action == "start" {
			p["ai"] = x.AI
			p["continuous"] = true
		} else {
			p["discovery_id"] = x.DiscoveryID
			p["revision"] = x.Revision
		}
		if x.StopID > 0 {
			p["stop_id"] = x.StopID
			p["stop_revision"] = x.StopRevision
		}
	}
	if name == "manage_loop" {
		p["enabled"] = x.Enabled
		p["target"] = x.Target
		p["expected_updated_at"] = x.Expected
	}
	return p
}

func (x args) notice(name string) string {
	switch name {
	case "generate_ai", "manage_discovery":
		if name == "generate_ai" || x.AI {
			return "Paid OpenRouter request. Sends app text and known keywords for up to 100 suggestions. Continuous discovery can incur recurring charges.\nÜcretli OpenRouter. Uygulama metni ve bilinen kelimeler gönderilir. En fazla 100 öneri. Sürekli keşifte ücret tekrarlanabilir."
		}
		return "Manage continuous discovery. Resume may use Apple quota and the previously authorized paid model. Delete keeps search history.\nSürekli keşfi yönetir. Devam etmek Apple kotasını ve önceden onaylı ücretli modeli kullanabilir. Silme arama geçmişini korur."
	case "manage_apps":
		if x.Action == "remove" {
			return "Stop discovery plans for this app in all markets. Independent watches and history are kept.\nTüm pazarlardaki keşif planları durur. Bağımsız takipler ve geçmiş korunur."
		}
	case "manage_watch":
		switch x.Action {
		case "start":
			return "Search each keyword every 24 hours with bulk Lookup off.\nHer kelime 24 saatte bir aranır. Toplu Lookup kapalı."
		case "hide":
			return "Hide this entry from the list. Tracking continues.\nYalnız listeden gizler, takip devam eder."
		case "stop":
			return "Remove the schedule. History and current jobs are kept.\nTakvim kaldırılır. Geçmiş ve mevcut işler korunur."
		}
		return "Change tracking settings. Enabling Lookup can send additional requests for every result.\nTakip ayarları değişir. Lookup açıkken tüm sonuçlar için ek istekler yapılabilir."
	case "manage_loop":
		return "Change automatic discovery. While enabled, searches, details and subtitles can consume quota continuously.\nGenel otomatik keşif değişir. Açıkken aramalar, ayrıntılar ve alt başlıklar sürekli kota kullanabilir."
	case "manage_job":
		if x.Action == "replay" {
			return "Reprocess the archive locally.\nYalnız arşivi yeniden işle."
		}
		return "Affects the entire job group. Retrying can use Apple quota.\nTüm iş grubunu etkiler. Yeniden deneme Apple kotasını kullanabilir."
	case "manage_lookup":
		return "Request app details from Apple. Tracking repeats daily. Subtitle checks cover the first 10 results.\nApple ayrıntı istekleri. Track günlük tekrarlanır. Alt başlık kontrolü ilk 10 ile sınırlı."
	case "search_batch":
		return "Search each submitted keyword once. Tracking and bulk Lookup stay off. These searches may use Apple quota.\nGönderilen her kelime bir kez aranır. Takip ve toplu Lookup açılmaz. Aramalar Apple kotasını kullanabilir."
	}
	return "Update the app list.\nUygulama listesi güncellenecek."
}

// Compare the approved scope again under domain locks in the acceptance transaction.
func (a *adapter) snapshot(ctx context.Context, tx pgx.Tx, name string, x args) (string, error) {
	var db jobs.CommandDB = a.pool
	if tx != nil {
		db = tx
	}
	d := x.discovery()
	out := object{}
	if name == "generate_ai" || x.AI {
		v, e := search.ModelScope(ctx, db)
		if e != nil {
			return "", e
		}
		out["OpenRouter"] = v
	}
	switch name {
	case "manage_loop":
		v, e := search.LoopSettings(ctx, db)
		if e != nil {
			return "", e
		}
		if !v.UpdatedAt.Equal(x.Expected) {
			return "", publicError("scope_changed")
		}
		out["current"] = v
	case "manage_apps":
		if x.Action == "remove" {
			for _, id := range x.Apps {
				v, e := catalog.MembershipScope(ctx, db, id)
				if e != nil {
					return "", e
				}
				out[fmt.Sprint(id)] = v
			}
		}
	case "manage_discovery":
		var state json.RawMessage
		if e := db.QueryRow(ctx, `SELECT coalesce(json_agg(q ORDER BY q.id),'[]') FROM (SELECT id,revision,track_id,country,locale,ai_settings_at FROM discoveries WHERE id=$1 OR state IN ('running','waiting')) q`, x.DiscoveryID).Scan(&state); e != nil {
			return "", e
		}
		out["scope"] = state
	case "manage_job", "manage_lookup":
		if x.Run > 0 {
			v, e := jobs.RunScope(ctx, db, x.Kind, x.Run, x.Action == "subtitles")
			if e != nil {
				return "", e
			}
			out["group"] = v
		}
	case "manage_watch":
		for _, id := range x.Watches {
			v, e := search.WatchSettings(ctx, db, id)
			if e != nil {
				return "", e
			}
			out[fmt.Sprint(id)] = v
		}
	case "search_batch":
		if x.Source == "agent" {
			var c search.CandidateCheck
			check := func(t pgx.Tx) error { var e error; c, e = d.Candidates(ctx, t, x.Terms, tx != nil); return e }
			var e error
			if tx != nil {
				e = check(tx)
			} else {
				e = pgx.BeginFunc(ctx, a.pool, check)
			}
			if e != nil {
				return "", e
			}
			if !slices.Equal(c.Available, x.Terms) {
				return "", publicError("revalidate_candidates")
			}
		}
	}
	return encode(out), nil
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (a *adapter) apply(ctx context.Context, tx pgx.Tx, id, name string, x args) error {
	s := a.s
	d := x.discovery()
	link := func(k string, target, app int64, src string) error {
		return jobs.Link(ctx, tx, id, k, target, app, src)
	}
	tickets := func(items []catalog.Ticket, e error) error {
		if e != nil {
			return e
		}
		for _, t := range items {
			if t.Shared {
				t.Source = "shared"
			}
			if e = link("lookup", t.RunID, t.TrackID, t.Source); e != nil {
				return e
			}
		}
		return nil
	}
	switch name {
	case "manage_apps":
		if x.Action == "add" {
			if _, e := catalog.TrackApps(ctx, tx, x.Apps); e != nil {
				return e
			}
		}
		for _, app := range x.Apps {
			if x.Action == "remove" {
				if _, e := catalog.UntrackApp(ctx, tx, app); e != nil {
					return e
				}
			}
			if e := link("app", app, app, x.Action); e != nil {
				return e
			}
		}
	case "manage_watch", "search_batch", "keyword_current":
		for _, w := range x.Watches {
			var e error
			switch x.Action {
			case "hide":
				e = search.HideSearch(ctx, tx, w)
			case "stop":
				e = search.Untrack(ctx, tx, w)
			case "update":
				e = search.UpdateWatch(ctx, tx, w, x.Hours, x.Lookup)
			default:
				e = s.SetActiveIn(ctx, tx, w, x.Action == "resume")
			}
			if e != nil {
				return e
			}
			if e = link("watch", w, 0, x.Action); e != nil {
				return e
			}
		}
		terms := slices.Clone(x.Terms)
		slices.SortFunc(terms, func(a, b string) int { return strings.Compare(apple.KeywordKey(a), apple.KeywordKey(b)) })
		for _, term := range terms {
			opts := search.Options{KeepHidden: name == "keyword_current" || x.Source == "agent"}
			switch name {
			case "manage_watch":
				opts.Every = 24 * time.Hour
				opts.StartOnly = true
			case "keyword_current":
				opts.RequestID = x.Request
			default:
				opts.RequestID = uuid()
			}
			t, e := s.StartIn(ctx, tx, apple.Query{Term: term, Country: d.Country, Locale: d.Locale}, opts)
			if e != nil {
				return e
			}
			if x.Source == "agent" {
				if e = search.LinkAgent(ctx, tx, x.App, t); e != nil {
					return e
				}
			}
			if t.Shared {
				t.Source = "shared"
			}
			if e = link("search", t.RunID, x.App, t.Source); e != nil {
				return e
			}
		}
	case "app_current", "manage_lookup":
		q := apple.LookupQuery{IDs: []int64{x.App}, Country: d.Country, Locale: d.Locale}
		switch x.Action {
		case "pause":
			if e := s.Catalog.PauseIn(ctx, tx, q); e != nil {
				return e
			}
			return link("app", x.App, x.App, "pause")
		case "search_results":
			return tickets(s.ArchivedIn(ctx, tx, x.Run, true))
		case "subtitles":
			_, e := s.SubtitlesIn(ctx, tx, x.Run, id)
			return e
		default:
			return tickets(s.Catalog.StartIn(ctx, tx, q, x.Action == "track"))
		}
	case "manage_loop":
		var target *search.LoopTarget
		if x.Enabled {
			target = &search.LoopTarget{Mode: x.Target, Country: d.Country, Locale: d.Locale}
		}
		if _, e := s.GlobalSwitch(ctx, tx, x.Enabled, target); e != nil {
			return e
		}
		return link("loop", 1, 0, "setting")
	case "generate_ai":
		d.Limit = 100
		r, e := s.GenerateAIIn(ctx, tx, d)
		if e != nil {
			return e
		}
		if r == nil || r.RunID == 0 {
			return search.ErrAIMetadata
		}
		return link("ai", r.RunID, x.App, r.State)
	case "manage_discovery":
		v, e := s.ChangeDiscovery(ctx, tx, search.DiscoveryChange{Action: x.Action, RequestID: x.Request, App: x.App, Country: d.Country, Locale: d.Locale, AI: x.AI, ID: x.DiscoveryID, Revision: x.Revision, StopID: x.StopID, StopRevision: x.StopRevision})
		if e != nil {
			return e
		}
		return link("loop", v.ID, x.App, x.Action)
	case "manage_job":
		kind := x.Kind
		if x.Action == "replay" {
			var e error
			switch kind {
			case "lookup":
				e = s.Catalog.ProcessIn(ctx, tx, x.Run)
			case "ads":
				e = s.Ads.ReplayIn(ctx, tx, x.Run)
			default:
				_, e = s.ArchivedIn(ctx, tx, x.Run, false)
			}
			if e != nil {
				return e
			}
			return link(kind, x.Run, 0, "replay")
		}
		cancel, retry := s.CancelIn, s.RetryIn
		if kind == "lookup" {
			cancel, retry = s.Catalog.CancelIn, s.Catalog.RetryIn
		}
		f := cancel
		if x.Action == "retry" {
			f = retry
		}
		r, e := f(ctx, tx, x.Run)
		if e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return e
			}
			return publicError("job_no_longer_eligible")
		}
		return link(kind, r.RunID, 0, r.Action)
	}
	return nil
}
