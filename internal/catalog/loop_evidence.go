package catalog

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"findaso/internal/apple"
	"github.com/jackc/pgx/v5"
)

type LoopCheck struct {
	Changed                                  bool // A previous observation belongs to another title/version period.
	Description                              string
	Page                                     apple.ProductPage
	Version                                  string
	Source, LookupAttempt                    int64
	Observed                                 time.Time
	LookupRun                                int64
	LookupState                              string
	LookupReceived                           *time.Time
	IdentitySince                            time.Time
	IdentityStart, LastLookup, DescriptionID int64
}

// Decode fields independently, including metadata containing escaped NULs.
// Invalid optional data must not invalidate an otherwise usable observation.
func loopFields(body []byte) (title, version, link, description string) {
	var raw struct {
		Name        json.RawMessage `json:"trackName"`
		Version     json.RawMessage `json:"version"`
		Link        json.RawMessage `json:"trackViewUrl"`
		Description json.RawMessage `json:"description"`
	}
	if json.Unmarshal(body, &raw) != nil {
		return
	}
	field := func(b json.RawMessage) string {
		var s string
		if json.Unmarshal(b, &s) != nil {
			return ""
		}
		return strings.ReplaceAll(s, "\x00", "�")
	}
	return field(raw.Name), field(raw.Version), field(raw.Link), field(raw.Description)
}

// Walk receipt order in one batch. A scheduler tick may cover A -> B -> A,
// or B may have been archived before its parser caught up. Never bridge
// the intervening identity, even if the current fields match the first A.
// Keep at most one summary per requested app in memory.
func InspectLoop(ctx context.Context, tx pgx.Tx, countries, locales []string, ids []int64) ([]LoopCheck, error) {
	return inspectLoop(ctx, tx, countries, locales, ids, math.MaxInt64)
}

// Filter before lag so a late observation in the next intake cannot
// split (or extend) an identity in a round that has already started.
func inspectLoop(ctx context.Context, tx pgx.Tx, countries, locales []string, ids []int64, generation int64) ([]LoopCheck, error) {
	rows, err := tx.Query(ctx, `SELECT x.ord,x.id,x.country,x.locale,i.attempt_id,i.observed_at,CASE WHEN NOT i.repeated THEN v.metadata END,i.repeated,
        CASE WHEN i.kind='rank' THEN (SELECT s.name FROM search_results s JOIN search_runs r ON r.id=s.run_id
             WHERE r.attempt_id=i.attempt_id AND s.track_id=x.id ORDER BY s.position LIMIT 1) END,
        coalesce(i.source='lookup',false),coalesce(t.run_id,0),coalesce(r.state,''),l.received_at,coalesce(l.attempt_id,0)
        FROM unnest($1::text[],$2::text[],$3::bigint[]) WITH ORDINALITY x(country,locale,id,ord)
        LEFT JOIN lookup_targets t ON (t.country,t.locale,t.track_id)=(x.country,x.locale,x.id)
        LEFT JOIN lookup_runs r ON r.id=t.run_id
        LEFT JOIN LATERAL (
            SELECT attempt_id,received_at FROM app_observations
            WHERE track_id=x.id AND country=x.country AND locale=x.locale AND source='lookup'
            ORDER BY received_at DESC,attempt_id DESC LIMIT 1
        ) l ON true
        JOIN LATERAL (
            SELECT c.attempt_id,c.observed_at,c.kind,o.source,o.version_id,
                coalesce(o.version_id=lag(o.version_id) OVER (ORDER BY c.observed_at DESC,c.attempt_id DESC),false) AS repeated
            FROM catalog_loop_inputs c LEFT JOIN app_observations o
              ON c.kind='app' AND o.attempt_id=c.attempt_id AND o.track_id=c.track_id
            WHERE c.country=x.country AND c.locale=x.locale AND c.track_id=x.id AND c.kind IN ('app','rank')
              AND c.generation<=$4
              -- A pre-007 rank contains only a name. Replay can add the app
              -- for the same receipt after the current input has been frozen.
              AND (c.kind='app' OR NOT EXISTS (
                  SELECT FROM catalog_loop_inputs newer
                  WHERE newer.attempt_id=c.attempt_id AND newer.track_id=c.track_id
                    AND newer.kind='app' AND newer.generation<=$4))
        ) i ON true
        LEFT JOIN app_versions v ON v.id=i.version_id AND NOT i.repeated
        ORDER BY x.ord,i.observed_at DESC,i.attempt_id DESC`, countries, locales, ids, generation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoopCheck
	var last int64
	var past bool
	for rows.Next() {
		var a LoopCheck
		var raw []byte
		var name *string
		var lookup, repeated bool
		var ord int64
		p := &a.Page
		if err = rows.Scan(&ord, &p.ID, &p.Country, &p.Locale, &a.Source, &a.Observed, &raw, &repeated, &name, &lookup, &a.LookupRun, &a.LookupState, &a.LookupReceived, &a.LastLookup); err != nil {
			return nil, err
		}
		if ord == last && past {
			continue
		}
		// Preserve every receipt and source type, without transferring a
		// byte-identical description again for consecutive observations.
		if repeated {
			current := &out[len(out)-1]
			current.IdentityStart, current.IdentitySince = a.Source, a.Observed
			if lookup && current.LookupAttempt == 0 {
				current.LookupAttempt = a.Source
			}
			continue
		}
		var description string
		p.Title, a.Version, p.Link, description = loopFields(raw)
		if name != nil {
			p.Title = *name
		}
		if ord != last {
			out = append(out, a)
			last, past = ord, false
		}
		current := &out[len(out)-1]
		if current.Page.Title != p.Title || current.Version != a.Version {
			current.Changed = true
			past = true
			continue
		}
		current.IdentityStart, current.IdentitySince = a.Source, a.Observed
		if lookup && current.LookupAttempt == 0 {
			current.LookupAttempt = a.Source
		}
		if current.DescriptionID == 0 && description != "" {
			current.DescriptionID = a.Source
			current.Description = description
		}
		if current.Page.URL() == "" && p.URL() != "" {
			current.Page.Link = p.Link
		}
	}
	return out, rows.Err()
}

// A published page is immutable once the intake generation has advanced.
func ReadyLoopSources(ctx context.Context, tx pgx.Tx, country, locale string, generation, after int64, size int) ([]LoopSource, int64, error) {
	rows, err := tx.Query(ctx, `SELECT i.track_id,i.source_id,i.subtitle_id,coalesce(a.subtitle,''),v.metadata,dv.metadata,
        CASE WHEN o.version_id IS NULL THEN (SELECT s.name FROM search_results s JOIN search_runs r ON r.id=s.run_id
          WHERE r.attempt_id=i.source_id AND s.track_id=i.track_id ORDER BY s.position LIMIT 1) END
        FROM loop_ready_sources i LEFT JOIN app_observations o ON o.attempt_id=i.source_id AND o.track_id=i.track_id
        LEFT JOIN app_versions v ON v.id=o.version_id
        LEFT JOIN app_observations l ON l.attempt_id=i.description_id AND l.track_id=i.track_id
        LEFT JOIN app_versions dv ON dv.id=l.version_id AND i.description_id<>i.source_id
        LEFT JOIN app_subtitles a ON a.request_id=i.subtitle_id
        WHERE i.country=$1 AND i.locale=$2 AND i.generation=$3 AND i.track_id>$4
        ORDER BY i.track_id LIMIT $5`, country, locale, generation, after, size)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	var out []LoopSource
	for rows.Next() {
		var a LoopSource
		var raw, description []byte
		var name *string
		if err = rows.Scan(&a.ID, &a.Attempt, &a.SubtitleID, &a.Subtitle, &raw, &description, &name); err != nil {
			return nil, after, err
		}
		a.Title, _, _, a.Description = loopFields(raw)
		if name != nil {
			a.Title = *name
		}
		if a.Description == "" {
			_, _, _, a.Description = loopFields(description)
		}
		after = a.ID
		out = append(out, a)
	}
	return out, after, rows.Err()
}
