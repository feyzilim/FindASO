package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"time"

	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"findaso/internal/search"
)

func (a *adapter) wait(ctx context.Context, x args) (object, error) {
	deadline := time.Now().Add(time.Duration(x.Wait) * time.Second)
	for {
		out, e := a.progress(ctx, x.Operation+x.Request, x.Request != "", x.Size, x.Offset)
		if e != nil || out["pending"] != true || time.Until(deadline) <= 0 {
			return out, e
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(time.Until(deadline), 2*time.Second)):
		}
	}
}

func (a *adapter) progress(ctx context.Context, key string, byRequest bool, size, offset int) (object, error) {
	op, e := jobs.Receipt(ctx, a.pool, key, byRequest, nil)
	if e != nil {
		return nil, e
	}
	var scope struct{ Parameters args }
	if e = json.Unmarshal(op.Scope, &scope); e != nil {
		return nil, e
	}
	x := scope.Parameters
	opportunity := x.Purpose == "opportunity"
	v, items, e := jobs.OperationPage(ctx, a.pool, op.ID, opportunity, size, offset)
	if e != nil {
		return nil, e
	}
	out := object{"operation_id": op.ID, "request_id": op.RequestID, "tool": op.Tool, "created_at": op.Created, "scope": op.Scope, "progress": v}
	if offset+size < v.Total {
		out["next_cursor"] = strconv.Itoa(offset + size)
	}
	ids := []int64{}
	for _, item := range items {
		if item.Kind == "search" {
			ids = append(ids, item.Target)
		}
	}
	var readings map[string]json.RawMessage
	if len(ids) > 0 {
		readings, e = search.MeasurementPage(ctx, a.pool, ids, x.App)
		if e != nil {
			return nil, e
		}
	}
	rows := []object{}
	for _, item := range items {
		j := object{"kind": item.Kind, "source": item.Source, "state": item.State}
		if item.App != 0 {
			j["app_id"] = item.App
		}
		switch item.Kind {
		case "plan":
			j["settings"], e = x.discovery().PlanScope(ctx, a.pool)
		case "loop":
			if op.Tool == "manage_discovery" {
				j["discovery_id"] = item.Target
				out["discovery_id"] = item.Target
				var details bytes.Buffer
				e = a.s.Discoveries(ctx, item.Target, 0, 1, &details)
				if e == nil {
					j["discovery"] = json.RawMessage(details.Bytes())
				}
				break
			}
			j["settings"], e = search.LoopSettings(ctx, a.pool)
		case "app":
			j["app_id"] = item.App
		case "watch":
			j["settings"], e = search.WatchSettings(ctx, a.pool, item.Target)
		default:
			j["run_id"] = item.Target
			switch item.Kind {
			case "ai":
				j["result"], e = x.discovery().AIHistory(ctx, a.pool, item.Target)
			case "subtitles":
				j["run_id"] = x.Run
				j["subtitle_request_id"] = item.Target
			case "search":
				j["result"] = readings[strconv.FormatInt(item.Target, 10)]
				if op.Tool == "keyword_current" && x.App == 0 && item.State == "done" {
					var buf bytes.Buffer
					if e = search.Results(ctx, a.pool, &buf, item.Target); e == nil {
						var r struct{ Results json.RawMessage }
						e = json.Unmarshal(buf.Bytes(), &r)
						j["results"] = r.Results
					}
				}
			case "lookup":
				if item.App > 0 {
					j["result"], e = catalog.ScopedLookup(ctx, a.pool, item.Target, item.App, op.Tool == "app_current")
				}
			}
		}
		if e != nil {
			return nil, e
		}
		rows = append(rows, j)
	}
	out["items"] = rows
	if op.Planning != "" {
		out["planning"] = op.Planning
		out["planned_at"] = op.Planned
	}
	state := "done"
	waiting := v.Pending > 0
	missing := 0
	if opportunity && !waiting {
		var pending int
		missing, pending, e = search.ScoreAvailability(ctx, a.pool, op.ID)
		if e != nil {
			return nil, e
		}
		waiting = pending > 0
		if missing > 0 {
			session, e := a.s.Ads.SessionStatus(ctx)
			if e != nil {
				return nil, e
			}
			why := "not_measured_or_unscored"
			switch {
			case pending > 0:
				why = "measuring"
			case x.Market.Country == "VE" || x.Market.Country == "YE":
				why = "automatic_storefront_excluded"
			case session.State != "active":
				why = "session_" + session.State
			}
			out["popularity"] = object{"missing": missing, "pending": pending, "reason": why}
		}
	}
	if op.Tool == "manage_discovery" && (x.Action == "once" || x.Action == "daily") && op.Planned == nil {
		waiting = true
	}
	switch {
	case waiting:
		state = "waiting"
		out["next_check_at"] = time.Now().UTC().Add(3 * time.Second)
	case op.Planning == "cancelled" || op.Planning == "lookup_cancelled":
		state = "cancelled"
	case op.Tool == "manage_job" && x.Action == "cancel":
		state = "done"
	case v.Total > 0 && v.Cancelled == v.Total:
		state = "cancelled"
	case v.Total > 0 && v.Failed == v.Total || op.Planning == "lookup_failed":
		state = "failed"
	case missing > 0 || v.Failed+v.Cancelled+v.Missing > 0 || op.Planning == "missing_title" || op.Planning == "lookup_empty":
		state = "partial"
	}
	out["pending"] = waiting
	out["state"] = state
	return out, nil
}
