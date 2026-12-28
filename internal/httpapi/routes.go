package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/ads"
	"findaso/internal/apple"
	"findaso/internal/apple/locales"
	"findaso/internal/archive"
	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"findaso/internal/search"
)

type routeRequest struct {
	*http.Request
	id    int64
	query url.Values
	out   bytes.Buffer
}

func register(mux *http.ServeMux, pool *pgxpool.Pool, s *search.Service) {
	handle := func(pattern string, fn func(*routeRequest) error, params ...string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			req := &routeRequest{Request: r}
			if err := req.parse(params); err != nil {
				respondError(w, err)
				return
			}
			// The CLI's row writers can fail part way through a result. Finish
			// the read and release the database connection before sending a 200.
			if err := fn(req); err != nil {
				respondError(w, err)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write(req.out.Bytes())
		})
	}

	handle("GET /api/v1/settings/openrouter", func(r *routeRequest) error {
		return r.result(s.AISettings(r.Context()))
	})
	handle("GET /api/v1/settings/openrouter/models", func(r *routeRequest) error {
		models, err := s.AIModels(r.Context())
		if err != nil {
			return invalid("OpenRouter model listesi alınamadı. Model kimliğini elle girebilirsiniz.")
		}
		return r.result(models, nil)
	})
	handle("POST /api/v1/settings/openrouter", func(r *routeRequest) error {
		var model, key string
		if err := r.body(map[string]any{"model": &model, "api_key": &key}); err != nil {
			return err
		}
		if err := s.SaveAI(r.Context(), model, key); err != nil {
			return err
		}
		return r.result(s.AISettings(r.Context()))
	})
	handle("DELETE /api/v1/settings/openrouter", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		if err := s.DeleteAI(r.Context()); err != nil {
			return err
		}
		return r.result(s.AISettings(r.Context()))
	})
	handle("GET /api/v1/dashboard", func(r *routeRequest) error {
		return search.Dashboard(r.Context(), pool, &r.out)
	})
	handle("GET /api/v1/dashboard/first-seen", func(r *routeRequest) error {
		limit, err := r.limit(10, 100)
		if err != nil {
			return err
		}
		offset, err := r.offset()
		if err != nil {
			return err
		}
		filters, err := r.keywordFilters(false)
		if err != nil {
			return err
		}
		page, err := search.FilteredFirstSeen(r.Context(), pool, limit, offset, r.query.Get("sort"), filters)
		if errors.Is(err, search.ErrFirstSeenQuery) {
			return invalid("Geçersiz sıralama.")
		}
		return r.result(page, err)
	}, withKeywordFilters("limit", "offset", "sort", "track_id")...)
	handle("GET /api/v1/locales", func(r *routeRequest) error {
		return r.result(locales.All(), nil)
	})
	handle("GET /api/v1/status", func(r *routeRequest) error {
		return safeStatus(r.Context(), pool, s, &r.out)
	})
	handle("GET /api/v1/apps", func(r *routeRequest) error {
		return r.result(catalog.TrackedApps(r.Context(), pool))
	})
	handle("POST /api/v1/apps/find", func(r *routeRequest) error {
		var q apple.Query
		if err := r.body(map[string]any{"name": &q.Term, "country": &q.Country, "locale": &q.Locale}); err != nil {
			return err
		}
		return r.result(s.FindApps(r.Context(), q))
	})
	handle("POST /api/v1/apps", func(r *routeRequest) error {
		var ids []int64
		if err := r.body(map[string]any{"ids": &ids}); err != nil {
			return err
		}
		if len(ids) == 0 || slices.Min(ids) <= 0 {
			return invalid("En az bir geçerli Apple uygulama kimliği girin.")
		}
		return r.result(catalog.TrackApps(r.Context(), pool, ids))
	})
	handle("DELETE /api/v1/apps/{id}", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		return r.result(catalog.UntrackApp(r.Context(), pool, r.id))
	})
	handle("GET /api/v1/apps/{id}/rankings", func(r *routeRequest) error {
		return search.TrackedRankings(r.Context(), pool, &r.out, r.id)
	})
	handle("GET /api/v1/apps/{id}/ranks", func(r *routeRequest) error {
		n, err := r.limit(50, 1000)
		if err != nil {
			return err
		}
		filters, err := r.keywordFilters(false)
		if err != nil {
			return err
		}
		err = search.FilteredRanks(r.Context(), pool, &r.out, r.id, n, search.RankQuery{
			Country: r.query.Get("country"), Locale: r.query.Get("locale"), Text: r.query.Get("q"), Filters: filters,
		})
		if errors.Is(err, search.ErrWatchQuery) {
			return invalid("Geçersiz arama filtresi.")
		}
		return err
	}, withKeywordFilters("limit", "country", "locale", "q")...)
	listDiscoveries := func(r *routeRequest) error {
		limit, err := r.limit(20, 100)
		if err != nil {
			return err
		}
		offset, err := r.offset()
		if err != nil {
			return err
		}
		var filter search.DiscoveryFilter
		filter.Sort = r.query.Get("sort")
		if r.query.Has("app_id") {
			if filter.App, err = positiveID(r.query.Get("app_id")); err != nil {
				return err
			}
		}
		if filter.Progress, err = r.bounds("progress"); err != nil {
			return err
		}
		if filter.Results, err = r.bounds("results"); err != nil {
			return err
		}
		err = s.DiscoveryPage(r.Context(), r.id, offset, limit, filter, &r.out)
		if errors.Is(err, search.ErrWatchQuery) {
			return invalid("Geçersiz arama filtresi.")
		}
		return err
	}
	handle("GET /api/v1/discoveries", listDiscoveries, "offset", "limit", "sort", "app_id", "min_progress", "max_progress", "min_results", "max_results")
	handle("GET /api/v1/discoveries/{id}", listDiscoveries)
	handle("GET /api/v1/discoveries/{id}/results", func(r *routeRequest) error {
		limit, err := r.limit(50, 100)
		if err != nil {
			return err
		}
		offset, err := r.offset()
		if err != nil {
			return err
		}
		filters, err := r.keywordFilters(false)
		if err != nil {
			return err
		}
		return s.DiscoveryResults(r.Context(), r.id, offset, limit, r.query.Get("sort"), filters, &r.out)
	}, withKeywordFilters("limit", "offset", "sort")...)
	for action, path := range map[string]string{"start": "POST /api/v1/discoveries", "pause": "POST /api/v1/discoveries/{id}/pause", "resume": "POST /api/v1/discoveries/{id}/resume", "delete": "DELETE /api/v1/discoveries/{id}"} {
		handle(path, func(r *routeRequest) error {
			c := search.DiscoveryChange{Action: action, ID: r.id}
			fields := map[string]any{"request_id": &c.RequestID}
			var app json.RawMessage
			if action == "start" {
				fields["app_id"] = &app
				fields["country"] = &c.Country
				fields["locale"] = &c.Locale
				fields["ai"] = &c.AI
				fields["ai_revision"] = &c.AIRevision
			} else {
				fields["revision"] = &c.Revision
			}
			if action == "start" || action == "resume" {
				fields["stop_id"] = &c.StopID
				fields["stop_revision"] = &c.StopRevision
			}
			if err := r.body(fields); err != nil {
				return err
			}
			if app != nil {
				var n json.Number
				if json.Unmarshal(app, &n) != nil {
					return search.ErrDiscoveryChange
				}
				id, err := positiveID(n.String())
				if err != nil {
					return err
				}
				c.App = id
			}
			return r.result(s.ChangeDiscovery(r.Context(), pool, c))
		})
	}
	handle("GET /api/v1/discovery-loop", func(r *routeRequest) error {
		country := r.query.Get("country")
		if !r.query.Has("country") {
			country = "US"
		}
		q, err := (apple.Query{Term: "loop", Country: country, Locale: r.query.Get("locale")}).Resolve()
		if err != nil || strings.TrimSpace(country) == "" {
			return invalid("Ülkeyi ve bu mağazada desteklenen dili kontrol edin.")
		}
		return r.result(search.LoopProgress(r.Context(), pool, q.Country, q.Locale))
	}, "country", "locale")
	handle("POST /api/v1/discovery-loop", func(r *routeRequest) error {
		var enabled *bool
		var raw json.RawMessage
		if err := r.body(map[string]any{"enabled": &enabled, "target": &raw}); err != nil {
			return err
		}
		if enabled == nil {
			return invalid("Geçersiz JSON alan değeri.")
		}
		var target *search.LoopTarget
		if raw != nil {
			target = &search.LoopTarget{}
			var country, locale *string
			if err := decodeFields(raw, map[string]any{"mode": &target.Mode, "country": &country, "locale": &locale}); err != nil {
				return err
			}
			if target.Mode == "all" && (country != nil || locale != nil) {
				return invalid("Geçersiz keşif hedefi.")
			}
			if country != nil {
				target.Country = *country
			}
			if locale != nil {
				target.Locale = *locale
			}
		}
		setting, err := s.GlobalSwitch(r.Context(), pool, *enabled, target)
		if errors.Is(err, search.ErrLoopTarget) {
			return invalid("Ülkeyi ve bu mağazada desteklenen dili kontrol edin.")
		}
		return r.result(setting, err)
	})
	handle("GET /api/v1/watches", func(r *routeRequest) error {
		if len(r.query) == 0 {
			return search.List(r.Context(), pool, &r.out)
		}
		limit, err := r.limit(20, 100)
		if err != nil {
			return err
		}
		offset, err := r.offset()
		if err != nil {
			return err
		}
		q := search.WatchQuery{Country: r.query.Get("country"), Locale: r.query.Get("locale"), Source: r.query.Get("source"),
			View: r.query.Get("view"), Text: r.query.Get("q"), Exact: r.query.Get("exact"), Sort: r.query.Get("sort"), Limit: limit, Offset: offset}
		q.Filters, err = r.keywordFilters(false)
		if err != nil {
			return err
		}
		page, err := search.ListWatches(r.Context(), pool, q)
		if errors.Is(err, search.ErrWatchQuery) {
			return invalid("Geçersiz arama filtresi.")
		}
		return r.result(page, err)
	}, withKeywordFilters("country", "locale", "source", "track_id", "view", "q", "exact", "sort", "limit", "offset")...)
	handle("DELETE /api/v1/watches/{id}/listing", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		return r.result(map[string]any{"watch_id": r.id, "hidden_from_searches": true}, search.HideSearch(r.Context(), pool, r.id))
	})
	handle("DELETE /api/v1/watches/{id}", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		return r.result(map[string]any{"watch_id": r.id, "active": false, "interval_seconds": 0}, search.Untrack(r.Context(), pool, r.id))
	})
	handle("GET /api/v1/watches/{id}/history", func(r *routeRequest) error {
		n, err := r.limit(50, 1000)
		if err != nil {
			return err
		}
		return search.History(r.Context(), pool, &r.out, r.id, n)
	}, "limit")
	handle("POST /api/v1/watches/{id}/{action}", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		switch action := r.PathValue("action"); action {
		case "refresh":
			return r.result(s.Refresh(r.Context(), r.id))
		case "pause", "resume":
			active := action == "resume"
			return r.result(map[string]any{"watch_id": r.id, "active": active}, s.SetActive(r.Context(), r.id, active))
		default:
			return errAction
		}
	})
	handle("POST /api/v1/searches", func(r *routeRequest) error {
		var q apple.Query
		var hours int
		var opts search.Options
		if err := r.body(map[string]any{
			"term": &q.Term, "country": &q.Country, "locale": &q.Locale,
			"lookup": &opts.Lookup, "every_hours": &hours, "start_only": &opts.StartOnly,
		}); err != nil {
			return err
		}
		if err := q.Validate(); err != nil {
			if errors.Is(err, apple.ErrShortKeyword) {
				return err
			}
			return invalid("Arama terimini, ülkeyi ve dili kontrol edin.")
		}
		if opts.StartOnly && hours == 0 {
			return invalid("Takip başlatmak için saat aralığı girin.")
		}
		// Check bounds before multiplying an untrusted integer by time.Hour.
		if hours != 0 && (hours < int(search.MinInterval/time.Hour) || hours > 365*24) {
			return invalid("Tek arama için 0, takip için 24 ile 8760 arasında bir saat değeri girin.")
		}
		opts.Every = time.Duration(hours) * time.Hour
		if ids := r.Header.Values("Idempotency-Key"); len(ids) != 0 {
			if len(ids) != 1 || ids[0] == "" {
				return search.ErrReceiptID
			}
			opts.RequestID = strings.ToLower(ids[0])
		}
		return r.result(s.Start(r.Context(), q, opts))
	})
	handle("GET /api/v1/search-receipts/{key}", func(r *routeRequest) error {
		return r.result(s.SearchReceipt(r.Context(), strings.ToLower(r.PathValue("key"))))
	})
	handle("GET /api/v1/searches/{id}", func(r *routeRequest) error {
		return search.Results(r.Context(), pool, &r.out, r.id)
	})
	handle("POST /api/v1/searches/{id}/{action}", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		switch r.PathValue("action") {
		case "subtitles":
			return r.result(s.Subtitles(r.Context(), r.id))
		case "lookup":
			return r.result(s.LookupSearch(r.Context(), r.id))
		case "replay":
			if err := s.Process(r.Context(), r.id); err != nil {
				return err
			}
			return search.Results(r.Context(), pool, &r.out, r.id)
		default:
			return errAction
		}
	})

	handle("GET /api/v1/lookups/{id}", func(r *routeRequest) error {
		return r.result(catalog.Run(r.Context(), pool, r.id))
	})
	handle("POST /api/v1/lookups/{id}/replay", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		if err := s.Catalog.Process(r.Context(), r.id); err != nil {
			return err
		}
		return r.result(catalog.Run(r.Context(), pool, r.id))
	})
	handle("GET /api/v1/apps/{id}/detail", func(r *routeRequest) error {
		q, err := r.storefront(nil)
		if err != nil {
			return err
		}
		return r.result(catalog.Detail(r.Context(), pool, r.id, q.Country, q.Locale))
	}, "country", "locale")
	handle("GET /api/v1/apps/{id}/keyword-suggestions", func(r *routeRequest) error {
		q, err := r.storefront(nil)
		if err != nil {
			return err
		}
		return r.result(s.KeywordSuggestions(r.Context(), q))
	}, "country", "locale")
	handle("GET /api/v1/apps/{id}/changes", func(r *routeRequest) error {
		q, err := r.storefront(nil)
		if err != nil {
			return err
		}
		var watch int64
		if r.query.Has("watch") {
			watch, err = positiveID(r.query.Get("watch"))
			if err != nil {
				return err
			}
		}
		return r.result(catalog.Changes(r.Context(), pool, r.id, q.Country, q.Locale, watch, r.query.Get("field")))
	}, "country", "locale", "watch", "field")
	handle("POST /api/v1/apps/{id}/lookup/{action}", func(r *routeRequest) error {
		q, err := r.storefront(nil)
		if err != nil {
			return err
		}
		switch action := r.PathValue("action"); action {
		case "pause":
			return r.result(map[string]any{"track_id": r.id, "active": false}, s.Catalog.Pause(r.Context(), q))
		case "once", "track":
			tickets, err := s.Catalog.Start(r.Context(), q, action == "track")
			if err != nil {
				return err
			}
			return r.result(tickets[0], nil)
		default:
			return errAction
		}
	})
	handle("GET /api/v1/apps/{id}/discovery/list", func(r *routeRequest) error {
		return s.DiscoveryList(r.Context(), r.id, &r.out)
	})
	handle("GET /api/v1/apps/{id}/discovery/{action}", func(r *routeRequest) error {
		q, err := r.storefront(nil)
		if err != nil {
			return err
		}
		maxLimit := search.MaxDiscoveryLimit
		if r.PathValue("action") == "history" {
			maxLimit = search.MaxHistoryPage
		}
		limit, err := r.limit(10, maxLimit)
		if err != nil {
			return err
		}
		d := search.Discovery{TrackID: r.id, Country: q.Country, Locale: q.Locale, Limit: limit}
		switch r.PathValue("action") {
		case "preview":
			for _, k := range withKeywordFilters("min_discovery", "max_discovery", "unknown_discovery") {
				if r.query.Has(k) {
					return invalid("Geçersiz arama filtresi.")
				}
			}
			if r.query.Has("sort") {
				return invalid("Sıralama yalnızca keşif geçmişinde kullanılabilir.")
			}
			if r.query.Has("offset") || r.query.Has("before") || r.query.Has("paged") || r.query.Has("anchor") {
				return invalid("Önizlemede sayfalama kullanılamaz.")
			}
			if r.query.Has("ai") && r.query.Get("ai") != "true" && r.query.Get("ai") != "false" {
				return invalid("Geçersiz AI seçimi.")
			}
			return r.result(s.PreviewWithAI(r.Context(), d, r.query.Get("ai") == "true"))
		case "history":
			if r.query.Has("ai") {
				return invalid("AI seçimi önizlemede kullanılabilir.")
			}
			offset, err := r.offset()
			if err != nil {
				return err
			}
			paged, err := r.paged()
			if err != nil {
				return err
			}
			if (paged && r.query.Has("before")) || (!paged && r.query.Has("anchor")) {
				return invalid("Geçersiz sayfalama seçimi.")
			}
			var before int64
			if r.query.Has("before") {
				if r.query.Has("offset") {
					return invalid("before ve offset birlikte kullanılamaz.")
				}
				before, err = positiveID(r.query.Get("before"))
				if err != nil {
					return err
				}
			}
			filters, err := r.keywordFilters(true)
			if err != nil {
				return err
			}
			if paged {
				var anchor int64
				if r.query.Has("anchor") {
					anchor, err = positiveID(r.query.Get("anchor"))
					if err != nil {
						return err
					}
				}
				return s.NumberedDiscoveryHistory(r.Context(), d, offset, anchor, r.query.Get("sort"), filters, &r.out)
			}
			return s.FilteredDiscoveryHistoryPage(r.Context(), d, offset, before, r.query.Get("sort"), filters, &r.out)
		default:
			return errAction
		}
	}, withKeywordFilters("country", "locale", "limit", "offset", "before", "paged", "anchor", "ai", "sort", "min_discovery", "max_discovery", "unknown_discovery")...)
	handle("POST /api/v1/apps/{id}/discovery/{action}", func(r *routeRequest) error {
		action := r.PathValue("action")
		d := search.Discovery{TrackID: r.id, Limit: 10}
		var limit *int
		var unlimited, ai bool
		var extra map[string]any
		switch action {
		case "once", "enable":
			extra = map[string]any{"limit": &limit, "unlimited": &unlimited, "ai": &ai}
		case "ai":
			q, err := r.storefront(nil)
			if err != nil {
				return err
			}
			d.Country, d.Locale = q.Country, q.Locale
			return r.result(s.GenerateAI(r.Context(), d))
		case "disable":
		default:
			return errAction
		}
		q, err := r.storefront(extra)
		if err != nil {
			return err
		}
		if unlimited {
			if limit != nil {
				return invalid("Sınırsız keşif için kelime sayısını kaldırın.")
			}
			d.Limit = 0
		} else if limit != nil {
			if *limit < 1 || *limit > search.MaxDiscoveryLimit {
				return invalid("Geçerli bir pozitif kelime sayısı girin.")
			}
			d.Limit = *limit
		}
		d.Country, d.Locale = q.Country, q.Locale
		if action != "disable" {
			return invalid("Sürekli keşif için /api/v1/discoveries kullanın.")
		}
		if err := s.ConfigureDiscoveryAI(r.Context(), action, d, ai); err != nil {
			return err
		}
		return s.DiscoveryList(r.Context(), r.id, &r.out)
	})

	handle("GET /api/v1/jobs", func(r *routeRequest) error {
		opts := jobs.ListOptions{State: r.query.Get("state"), Kind: r.query.Get("kind"), Sort: r.query.Get("sort")}
		var err error
		opts.Limit, err = r.limit(50, 200)
		if err != nil {
			return err
		}
		opts.Offset, err = r.offset()
		if err != nil {
			return err
		}
		if !slices.Contains([]string{"", "all", "lookup", "search"}, opts.Kind) ||
			!slices.Contains([]string{"", "all", "pending", "cancelled", "failed"}, opts.State) {
			return invalid("İş türünü ve durumunu kontrol edin.")
		}
		attempts, err := r.bounds("attempts")
		if err != nil {
			return err
		}
		opts.MinAttempts, opts.MaxAttempts = attempts.Min, attempts.Max
		paged, err := r.paged()
		if err != nil {
			return err
		}
		if paged {
			return r.result(jobs.ListPage(r.Context(), pool, opts))
		}
		return r.result(jobs.List(r.Context(), pool, opts))
	}, "state", "kind", "limit", "offset", "sort", "min_attempts", "max_attempts", "paged")
	handle("POST /api/v1/jobs/{kind}/{id}/{action}", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		cancel, retry := s.Cancel, s.Retry
		switch r.PathValue("kind") {
		case "lookup":
			cancel, retry = s.Catalog.Cancel, s.Catalog.Retry
		case "search":
		default:
			return invalid("İş türü search veya lookup olmalı.")
		}
		switch r.PathValue("action") {
		case "cancel":
			return r.result(cancel(r.Context(), r.id))
		case "retry":
			return r.result(retry(r.Context(), r.id))
		default:
			return errAction
		}
	})
	// The cookie is accepted and never returned. SessionStatus has no field for it.
	handle("GET /api/v1/ads/session", func(r *routeRequest) error {
		return r.result(s.Ads.SessionStatus(r.Context()))
	})
	handle("POST /api/v1/ads/session", func(r *routeRequest) error {
		var app int64
		var cookie string
		if err := r.body(map[string]any{"app_id": &app, "cookie": &cookie}); err != nil {
			return err
		}
		switch err := s.Ads.SaveSession(r.Context(), app, cookie); {
		case errors.Is(err, ads.ErrBadSession):
			return invalid("Uygulama kimliğini ve Cookie başlığının değerini kontrol edin.")
		case errors.Is(err, ads.ErrNoSessionKey):
			return invalid("Bu kurulumda oturum saklama kapalı.")
		case err != nil:
			return err
		}
		return r.result(s.Ads.SessionStatus(r.Context()))
	})
	handle("POST /api/v1/ads/session/measurement", func(r *routeRequest) error {
		var enabled *bool
		if err := r.body(map[string]any{"enabled": &enabled}); err != nil {
			return err
		}
		if enabled == nil {
			return invalid("Ölçüm seçimi gerekli.")
		}
		if err := s.Ads.MeasureSession(r.Context(), *enabled); errors.Is(err, ads.ErrNoSession) {
			return invalid("Önce etkin bir Apple Ads oturumu kaydedin.")
		} else if err != nil {
			return err
		}
		return r.result(s.Ads.SessionStatus(r.Context()))
	})
	handle("DELETE /api/v1/ads/session", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		if err := s.Ads.DeleteSession(r.Context()); err != nil {
			return err
		}
		return r.result(s.Ads.SessionStatus(r.Context()))
	})
	handle("GET /api/v1/ads", func(r *routeRequest) error {
		return r.result(s.Ads.List(r.Context()))
	})
	report := func(r *routeRequest) error {
		data, _, err := s.Ads.Report(r.Context(), ads.Ticket{RunID: r.id, Reused: true})
		return r.result(data, err)
	}
	handle("GET /api/v1/ads/{id}", report)
	handle("POST /api/v1/ads/{id}/replay", func(r *routeRequest) error {
		if err := r.body(nil); err != nil {
			return err
		}
		if err := s.Ads.Process(r.Context(), r.id); err != nil {
			return err
		}
		return report(r)
	})
	mux.HandleFunc("GET /api/v1/raw/{id}", func(w http.ResponseWriter, r *http.Request) {
		req := &routeRequest{Request: r}
		if err := req.parse(nil); err != nil {
			respondError(w, err)
			return
		}
		record, err := archive.Load(r.Context(), pool, req.id)
		if err != nil {
			respondError(w, err)
			return
		}
		// Ignore the archived Content-Type and all other remote headers.
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="findaso-%d.bin"`, req.id))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(record.Body)
	})
}

func (r *routeRequest) result(data any, err error) error {
	if err != nil {
		return err
	}
	return json.NewEncoder(&r.out).Encode(data)
}

// The local CLI includes filesystem diagnostics if the disk report cannot
// be opened or parsed. Keep machine paths and file contents out of HTTP.
func safeStatus(ctx context.Context, pool *pgxpool.Pool, s *search.Service, out io.Writer) error {
	var buf bytes.Buffer
	if err := search.Status(ctx, pool, &buf); err != nil {
		return err
	}
	var status map[string]json.RawMessage
	if err := json.Unmarshal(buf.Bytes(), &status); err != nil {
		return err
	}
	switch string(status["storage"]) {
	case `"ok"`, `"not configured"`, `"stale database disk report"`, `"less than 1 GiB free on PostgreSQL volume"`:
	default:
		status["storage"] = json.RawMessage(`"unavailable"`)
	}
	workers, err := json.Marshal(s.WorkerStatus())
	if err != nil {
		return err
	}
	status["workers"] = workers
	status["live"] = json.RawMessage("true")
	return json.NewEncoder(out).Encode(status)
}

func positiveID(raw string) (int64, error) {
	id, err := strconv.ParseUint(raw, 10, 63)
	if err != nil || id == 0 {
		return 0, invalid("Kimlik pozitif bir tam sayı olmalı.")
	}
	return int64(id), nil
}

func (r *routeRequest) parse(params []string) error {
	var err error
	if raw := r.PathValue("id"); raw != "" {
		r.id, err = positiveID(raw)
		if err != nil {
			return err
		}
	}
	r.query, err = url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return invalid("Geçersiz sorgu.")
	}
	for k, values := range r.query {
		if len(values) != 1 || !slices.Contains(params, k) || !utf8.ValidString(values[0]) {
			return invalid("Bilinmeyen, geçersiz veya yinelenen sorgu alanı.")
		}
	}
	return nil
}

func (r *routeRequest) paged() (bool, error) {
	if !r.query.Has("paged") || r.query.Get("paged") == "false" {
		return false, nil
	}
	if r.query.Get("paged") == "true" {
		return true, nil
	}
	return false, invalid("Geçersiz sayfalama seçimi.")
}

func (r *routeRequest) offset() (int, error) {
	if !r.query.Has("offset") {
		return 0, nil
	}
	raw := r.query.Get("offset")
	n, err := strconv.Atoi(raw)
	// Keep the existing unsigned decimal syntax, including leading zeroes.
	if err != nil || strings.HasPrefix(raw, "+") || strings.HasPrefix(raw, "-") {
		return 0, invalid("Başlangıç değeri sıfır veya pozitif bir tam sayı olmalı.")
	}
	return n, nil
}

func (r *routeRequest) limit(fallback, max int) (int, error) {
	if !r.query.Has("limit") {
		return fallback, nil
	}
	n, err := strconv.ParseUint(r.query.Get("limit"), 10, 31)
	if err != nil || n == 0 || int(n) > max {
		return 0, invalid(fmt.Sprintf("Sınır 1 ile %d arasında olmalı.", max))
	}
	return int(n), nil
}

// Keep the original selection. In particular, an omitted locale must remain
// empty when the service records requested_locale for a new observation.
func (r *routeRequest) storefront(extra map[string]any) (apple.LookupQuery, error) {
	q := apple.LookupQuery{IDs: []int64{r.id}, Country: r.query.Get("country"), Locale: r.query.Get("locale")}
	if r.Method == http.MethodPost {
		fields := map[string]any{"country": &q.Country, "locale": &q.Locale}
		for key, target := range extra {
			fields[key] = target
		}
		if err := r.body(fields); err != nil {
			return q, err
		}
	}
	if _, err := q.Resolve(); err != nil {
		return q, invalid("Ülkeyi ve bu mağazada desteklenen dili kontrol edin.")
	}
	return q, nil
}

// Each request has a flat, explicit set of allowed fields. Reject duplicate
// keys and nulls that encoding/json would silently merge or ignore.
func (r *routeRequest) body(fields map[string]any) error {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(b) == 0 && r.Method == http.MethodDelete {
		return nil
	}
	return decodeFields(b, fields)
}

func decodeFields(b []byte, fields map[string]any) error {
	const malformed = invalid("Geçerli bir JSON nesnesi gönderin.")
	if !utf8.Valid(b) || !json.Valid(b) {
		return malformed
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return malformed
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return malformed
		}
		name := key.(string)
		target, ok := fields[name]
		if !ok {
			return invalid("Bilinmeyen veya yinelenen JSON alanı.")
		}
		delete(fields, name)
		var value json.RawMessage
		if dec.Decode(&value) != nil || bytes.Equal(value, []byte("null")) || json.Unmarshal(value, target) != nil {
			return invalid("Geçersiz JSON alan değeri.")
		}
	}
	return nil
}

type invalid string

func (e invalid) Error() string { return string(e) }

var errAction = errors.New("unknown action")

func writeRouteError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func respondError(w http.ResponseWriter, err error) {
	var bad invalid
	var tooLarge *http.MaxBytesError
	var conflict *search.DiscoveryConflict
	switch {
	case errors.As(err, &conflict):
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "Önce etkin keşfi durdurun.", "active_id": conflict.ID, "revision": conflict.Revision})
	case errors.Is(err, search.ErrDiscoveryStale):
		writeRouteError(w, 409, "Keşif değişti. Listeyi yenileyin.")
	case errors.Is(err, search.ErrDiscoveryChange):
		writeRouteError(w, 400, "Geçersiz keşif isteği.")
	case errors.Is(err, search.ErrFinderName):
		writeRouteError(w, 400, "Uygulama adını, ülkeyi ve dili kontrol edin.")
	case errors.Is(err, search.ErrFinderBusy):
		writeRouteError(w, 429, "App Store istek sınırına ulaşıldı.")
	case errors.Is(err, search.ErrFinderResponse):
		writeRouteError(w, 502, "App Store araması tamamlanamadı.")
	case errors.Is(err, apple.ErrShortKeyword):
		writeRouteError(w, http.StatusBadRequest, "Anahtar kelime en az 2 harf veya rakam içermeli.")
	case errors.Is(err, search.ErrScheduleExists):
		writeRouteError(w, http.StatusConflict, "Bu kelime için zaten takip var. Ayarlar korundu.")
	case errors.Is(err, search.ErrReceiptID):
		writeRouteError(w, http.StatusBadRequest, "Tek seferlik arama için geçerli bir istek kimliği girin.")
	case errors.Is(err, search.ErrReceiptConflict):
		writeRouteError(w, http.StatusConflict, "Bu istek kimliği başka bir arama için kullanıldı.")
	case errors.Is(err, search.ErrSubtitleWindow):
		writeRouteError(w, http.StatusConflict, "Alt başlıklar yalnızca son 24 saatteki aramalara eklenebilir.")
	case errors.Is(err, search.ErrHistorySort), errors.Is(err, jobs.ErrSort):
		writeRouteError(w, http.StatusBadRequest, "Geçersiz sıralama seçimi.")
	case errors.Is(err, search.ErrAISettings):
		writeRouteError(w, http.StatusBadRequest, "Ayarlar bölümünde geçerli bir OpenRouter API anahtarı ve model kaydedin.")
	case errors.Is(err, search.ErrAIMetadata):
		writeRouteError(w, http.StatusConflict, "Önce bu ülke ve dil için uygulama ayrıntılarını sorgulayın.")
	case errors.As(err, &bad):
		writeRouteError(w, http.StatusBadRequest, string(bad))
	case errors.As(err, &tooLarge):
		writeRouteError(w, http.StatusRequestEntityTooLarge, "İstek gövdesi çok büyük.")
	case errors.Is(err, errAction), errors.Is(err, pgx.ErrNoRows):
		writeRouteError(w, http.StatusNotFound, "Kayıt veya işlem bulunamadı.")
	case errors.Is(err, context.DeadlineExceeded):
		writeRouteError(w, http.StatusGatewayTimeout, "İşlem zaman aşımına uğradı.")
	case strings.HasPrefix(err.Error(), "app ") && strings.Contains(err.Error(), " is not "):
		writeRouteError(w, http.StatusNotFound, "Uygulama takip listesinde bulunamadı.")
	case strings.HasPrefix(err.Error(), "recurring watch "):
		writeRouteError(w, http.StatusNotFound, "Düzenli kelime takibi bulunamadı.")
	case strings.HasPrefix(err.Error(), "another mode is active"):
		writeRouteError(w, http.StatusConflict, "Önce bu mağazadaki mevcut keşif planını durdurun.")
	case strings.HasPrefix(err.Error(), "Apple response valid until "):
		writeRouteError(w, http.StatusConflict, "Kayıtlı yanıtın geçerlilik süresi daha uzun. Takip aralığını artırın.")
	case strings.HasPrefix(err.Error(), "search run ") && strings.HasSuffix(err.Error(), " not found"):
		writeRouteError(w, http.StatusNotFound, "Arama bulunamadı.")
	case strings.HasPrefix(err.Error(), "search run "), strings.HasPrefix(err.Error(), "lookup run "),
		strings.HasPrefix(err.Error(), "another search is pending"), strings.HasPrefix(err.Error(), "cannot retry "),
		strings.HasPrefix(err.Error(), "cannot cancel "), strings.HasPrefix(err.Error(), "ads run "),
		strings.HasPrefix(err.Error(), "no archived "), strings.HasPrefix(err.Error(), "cannot replay "),
		err.Error() == "expected a successful search run":
		writeRouteError(w, http.StatusConflict, "İşin mevcut durumu bu işleme uygun değil.")
	default:
		// Database diagnostics, filesystem paths and provider details stay private.
		writeRouteError(w, http.StatusInternalServerError, "İşlem tamamlanamadı.")
	}
}

func withKeywordFilters(keys ...string) []string {
	for _, name := range []string{"rank", "popularity", "difficulty"} {
		keys = append(keys, "min_"+name, "max_"+name, "unknown_"+name)
	}
	return keys
}

func (r *routeRequest) bounds(name string) (search.MetricRange, error) {
	var b search.MetricRange
	for prefix, dest := range map[string]**int{"min_": &b.Min, "max_": &b.Max} {
		key := prefix + name
		if r.query.Has(key) {
			v, err := strconv.ParseUint(r.query.Get(key), 10, 31)
			if err != nil {
				return b, invalid("Geçersiz arama filtresi.")
			}
			n := int(v)
			*dest = &n
		}
	}
	if b.Min != nil && b.Max != nil && *b.Min > *b.Max {
		return b, invalid("Geçersiz arama filtresi.")
	}
	if key := "unknown_" + name; r.query.Has(key) {
		switch r.query.Get(key) {
		case "true":
			b.Unknown = true
		case "false":
		default:
			return b, invalid("Geçersiz arama filtresi.")
		}
	}
	return b, nil
}

func (r *routeRequest) keywordFilters(history bool) (search.KeywordFilters, error) {
	var filters search.KeywordFilters
	if r.query.Has("track_id") {
		id, err := positiveID(r.query.Get("track_id"))
		if err != nil {
			return filters, err
		}
		filters.TrackID = id
	}
	for name, target := range map[string]*search.MetricRange{"rank": &filters.Rank, "popularity": &filters.Popularity, "difficulty": &filters.Difficulty, "discovery": &filters.Discovery} {
		bounds, err := r.bounds(name)
		if err != nil {
			return filters, err
		}
		*target = bounds
	}
	if !filters.Valid(history) {
		return filters, invalid("Geçersiz arama filtresi.")
	}
	return filters, nil
}
