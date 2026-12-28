package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/jobs"
)

const MaxDiscoveryLimit = 1<<31 - 1 // PostgreSQL integer
const MaxHistoryPage = 1000

type Discovery struct {
	TrackID int64
	Country string
	Locale  string
	Limit   int // 0 means an explicitly unlimited preview or scan, never a history page.
}

type discoveryPreview struct {
	AI             *AIResult   `json:"ai,omitempty"`
	TrackID        int64       `json:"track_id"`
	Country        string      `json:"country"`
	Locale         string      `json:"locale"`
	Name           string      `json:"name,omitempty"`
	MissingTitle   bool        `json:"missing_title"`
	HasDescription bool        `json:"has_description"`
	Candidates     []candidate `json:"candidates"`
}

func (d Discovery) resolve() (Discovery, error) {
	if d.TrackID <= 0 {
		return d, errors.New("expected a positive --app track ID")
	}
	q, err := (apple.LookupQuery{IDs: []int64{d.TrackID}, Country: d.Country, Locale: d.Locale}).Resolve()
	if err != nil {
		return d, err
	}
	d.Country, d.Locale = q.Country, q.Locale
	if d.Limit < 0 || d.Limit > MaxDiscoveryLimit {
		return d, errors.New("discovery limit is out of range")
	}
	return d, nil
}

func (d Discovery) notTracked() error {
	return fmt.Errorf("app %d is not tracked, use apps add %d first", d.TrackID, d.TrackID)
}

// Only an explicitly selected, active member may acquire a calendar. Lock
// membership before the plan to serialize against removal and its trigger.
func (s *Service) ConfigureDiscovery(ctx context.Context, action string, d Discovery) error {
	return s.ConfigureDiscoveryAI(ctx, action, d, false)
}

func (s *Service) ConfigureDiscoveryAI(ctx context.Context, action string, d Discovery, ai bool) error {
	return s.configurePlan(ctx, s.pool, action, d, ai, "")
}

// An approved start must not adopt an active plan inserted after preview.
func (s *Service) ConfigureApprovedPlan(ctx context.Context, tx pgx.Tx, action string, d Discovery, ai bool, operation string) error {
	if operation == "" {
		return errors.New("operation required")
	}
	return s.configurePlan(ctx, tx, action, d, ai, operation)
}
func (s *Service) configurePlan(ctx context.Context, db jobs.CommandDB, action string, d Discovery, ai bool, operation string) error {
	requested := d.Locale
	d, err := d.resolve()
	if err != nil {
		return err
	}
	if action == "disable" {
		_, err = db.Exec(ctx, `UPDATE app_discovery_plans SET mode='off',next_at=NULL,lookup_run_id=NULL,
            lookup_status=CASE WHEN lookup_status NOT IN ('pending','deferred') THEN lookup_status END
            WHERE track_id=$1 AND country=$2 AND locale=$3`, d.TrackID, d.Country, d.Locale)
		return err
	}
	mode := "once"
	if action == "enable" {
		mode = "daily"
	} else if action != "once" {
		return errors.New("unknown discovery action")
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT singleton FROM loop_settings FOR SHARE"); err != nil {
			return err
		}
		var managed bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM discoveries WHERE state IN ('running','waiting')) FROM loop_settings FOR SHARE").Scan(&managed); err != nil {
			return err
		}
		if managed {
			return ErrDiscoveryStale
		}
		err := tx.QueryRow(ctx, "SELECT FROM tracked_apps WHERE track_id=$1 AND active FOR SHARE", d.TrackID).Scan()
		if errors.Is(err, pgx.ErrNoRows) {
			return d.notTracked()
		}
		if err != nil {
			return err
		}
		if ai {
			if s.aiCipher == nil {
				return ErrAISettings
			}
			if err := tx.QueryRow(ctx, "SELECT FROM openrouter_settings WHERE id=1 FOR SHARE").Scan(); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrAISettings
				}
				return err
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO app_discovery_plans AS p(track_id,country,locale,mode,keyword_limit,next_at,requested_locale,use_ai,progress_reason)
            VALUES($1,$2,$3,$4,$5,now(),$6,$7,'scheduled')
            ON CONFLICT(track_id,country,locale) DO UPDATE SET mode=excluded.mode,use_ai=excluded.use_ai,
                progress_reason=CASE WHEN p.mode='off' THEN excluded.progress_reason ELSE p.progress_reason END,
                ai_notice=CASE WHEN p.mode<>'off' THEN p.ai_notice END,
                lookup_status=CASE WHEN p.mode<>'off' THEN p.lookup_status END,
                missing_title=CASE WHEN p.mode<>'off' THEN p.missing_title END,
                keyword_limit=excluded.keyword_limit,requested_locale=excluded.requested_locale,next_at=coalesce(p.next_at,now())
            WHERE p.mode='off' OR ($8 AND p.approved_model IS NULL AND p.mcp_operation IS NULL AND p.mode=excluded.mode AND p.use_ai=excluded.use_ai AND (p.candidate_batches IS NULL
                  OR (coalesce(p.keyword_limit,p.batch_size)=excluded.keyword_limit AND p.requested_locale=excluded.requested_locale)))`,
			d.TrackID, d.Country, d.Locale, mode, d.Limit, requested, ai, operation == "")
		if err == nil && tag.RowsAffected() == 0 {
			return fmt.Errorf("another mode is active, see discover list --app %d", d.TrackID)
		}
		if err == nil && operation != "" {
			return d.attachPlan(ctx, tx, operation, ai)
		}
		return err
	})
}

func (s *Service) DiscoveryList(ctx context.Context, trackID int64, out io.Writer) error {
	if trackID <= 0 {
		return errors.New("expected a positive --app track ID")
	}
	return writeRows(ctx, s.pool, out, `SELECT track_id,country,locale,requested_locale,mode,use_ai,coalesce(keyword_limit,batch_size) AS batch_size,
        coalesce(keyword_limit=0,false) AS unlimited,candidate_count,processed_count,current_search_count,next_at,lookup_run_id,
        last_planned_at,last_search_count,missing_title,progress_reason,ai_notice,
        CASE WHEN mode='off' AND lookup_status IN ('pending','deferred') THEN NULL ELSE lookup_status END AS lookup_status
        FROM app_discovery_plans
        WHERE track_id=$1 ORDER BY country,locale`, trackID)
}

// Keep the full Search response in the archive. This view reads only the
// selected target's best position, regardless of current list membership.
func (s *Service) DiscoveryHistory(ctx context.Context, d Discovery, out io.Writer) error {
	return s.DiscoveryHistoryPage(ctx, d, 0, 0, out)
}

func (s *Service) DiscoveryHistoryPage(ctx context.Context, d Discovery, offset int, before int64, out io.Writer) error {
	return s.SortedDiscoveryHistoryPage(ctx, d, offset, before, "", out)
}

var ErrHistorySort = errors.New("invalid discovery history sort")

// Keep the discovery and its candidate evidence on the original run. Only
// follow explicit retries (one child per run, strictly increasing IDs), never
// unrelated refreshes of the same watch. If there is no valid measurement
// yet, expose the latest retry's status and leave received_at absent.
const discoveryMeasurements = `WITH RECURSIVE chain AS (
    SELECT d.run_id,d.discovered_at,r.watch_id,r.state AS original_state,
           r.id,r.state,r.attempt_id,r.result_count,r.scheduled_at
    FROM app_discovery_searches d JOIN search_runs r ON r.id=d.run_id
    JOIN search_watches w ON w.id=r.watch_id
    WHERE d.track_id=$1 AND w.country=$2 AND w.locale=$3
    UNION ALL
    SELECT c.run_id,c.discovered_at,c.watch_id,c.original_state,
           r.id,r.state,r.attempt_id,r.result_count,r.scheduled_at
    FROM chain c JOIN search_runs r ON r.retry_of=c.id
), measured AS (
    SELECT DISTINCT ON (c.run_id) c.*,h.received_at,coalesce(h.received_at,c.discovered_at) AS event_at
    FROM chain c LEFT JOIN http_responses h ON c.state='done' AND h.attempt_id=c.attempt_id
    ORDER BY c.run_id,h.received_at DESC NULLS LAST,h.attempt_id DESC NULLS LAST,c.id DESC
) `

func (s *Service) SortedDiscoveryHistoryPage(ctx context.Context, d Discovery, offset int, before int64, sort string, out io.Writer) error {
	return s.FilteredDiscoveryHistoryPage(ctx, d, offset, before, sort, KeywordFilters{}, out)
}

func (s *Service) FilteredDiscoveryHistoryPage(ctx context.Context, d Discovery, offset int, before int64, sort string, filters KeywordFilters, out io.Writer) error {
	return s.discoveryHistory(ctx, d, offset, before, sort, filters, false, out)
}

// NumberedDiscoveryHistory includes a filtered count and optionally pins
// the newest visible run across jumps in chronological order.
func (s *Service) NumberedDiscoveryHistory(ctx context.Context, d Discovery, offset int, anchor int64, sort string, filters KeywordFilters, out io.Writer) error {
	return s.discoveryHistory(ctx, d, offset, anchor, sort, filters, true, out)
}

func (s *Service) discoveryHistory(ctx context.Context, d Discovery, offset int, boundary int64, sort string, filters KeywordFilters, numbered bool, out io.Writer) error {
	if !filters.Valid(true) {
		return ErrWatchQuery
	}
	order := "r.event_at DESC,d.run_id DESC"
	if sort != "" {
		// The before cursor only describes the default chronological order.
		field, desc := strings.CutPrefix(sort, "-")
		column := map[string]string{
			"discovery_score":  "k.discovery_score",
			"popularity_score": "pop.score",
			"difficulty_score": "kd.difficulty_score",
			"difficulty":       "kd.difficulty",
			"top1_difficulty":  "kd.top1_difficulty",
			"opportunity":      opportunity,
			"position":         "position",
			"scheduled_at":     "r.scheduled_at",
			"received_at":      "r.received_at",
		}[field]
		if column == "" || boundary != 0 {
			return ErrHistorySort
		}
		if desc {
			column += " DESC"
		}
		order = column + " NULLS LAST, " + order
	}
	if d.Limit < 1 || d.Limit > MaxHistoryPage || offset < 0 || boundary < 0 || (!numbered && offset > 0 && boundary != 0) {
		return errors.New("invalid discovery history page")
	}
	d, err := d.resolve()
	if err != nil {
		return err
	}
	args := []any{d.TrackID, d.Country, d.Locale, d.Limit, offset, boundary}
	// Use the same measured retry as the displayed position. Defer
	// reading positions until after pagination unless filtering or sorting.
	position := `CASE WHEN r.state='done' THEN
            (SELECT min(z.position) FROM search_results z WHERE z.run_id=r.id AND z.track_id=d.track_id)
        END`
	extra := ""
	if filters.Rank.active() {
		extra = " CROSS JOIN LATERAL (SELECT " + position + " AS pos) hit "
		position = "hit.pos"
	}
	conditions := filters.conditions(position, &args)
	fields := `SELECT d.track_id,d.run_id,r.original_state,r.id AS result_run_id,
        d.discovered_at,r.scheduled_at,r.received_at,w.term,w.country,w.locale,d.reason,
        d.ads_run_id,a.query->>'month' AS ads_month,d.score,k.discovery_score,` + popularityFields + `,` + difficultyFields + `,` + opportunity + ` AS opportunity,
        k.current_sources AS sources,r.state,r.result_count,
        ` + position + ` AS position `
	join := ` FROM measured r JOIN app_discovery_searches d ON d.track_id=$1 AND d.run_id=r.run_id
        JOIN search_watches w ON w.id=r.watch_id
        ` + popularityJoin + difficultyJoin + ` LEFT JOIN ads_runs a ON a.id=d.ads_run_id
        LEFT JOIN keyword_candidates k ON k.track_id=d.track_id AND k.run_id=d.run_id
        ` + extra
	// The legacy "before" cursor excludes its row. Numbered navigation
	// includes the first row of page one, then skips directly to the offset.
	op := "<"
	if numbered {
		op = "<="
	}
	where := ` WHERE ($6::bigint=0 OR (r.event_at,r.run_id)` + op + `(
             SELECT prev.event_at,prev.run_id FROM measured prev WHERE prev.run_id=$6)) ` + conditions
	page := fields + join + where + " ORDER BY " + order + " LIMIT $4 OFFSET $5"
	if !numbered {
		return writeRows(ctx, s.pool, out, discoveryMeasurements+page, args...)
	}
	countFrom := join
	if filters == (KeywordFilters{}) {
		countFrom = " FROM measured r "
	}
	sql := discoveryMeasurements + ` SELECT json_build_object(
		'total',(SELECT count(*)` + countFrom + where + `),
		'items',coalesce((SELECT json_agg(item) FROM (` + page + `) item),'[]'::json))`
	return writeObject(out, s.pool.QueryRow(ctx, sql, args...))
}

func (s *Service) PreviewDiscovery(ctx context.Context, d Discovery) (discoveryPreview, error) {
	return s.PreviewWithAI(ctx, d, false)
}

func (s *Service) GenerateAI(ctx context.Context, d Discovery) (*AIResult, error) {
	return s.GenerateAIIn(ctx, s.pool, d)
}

func (s *Service) GenerateAIIn(ctx context.Context, db jobs.CommandDB, d Discovery) (*AIResult, error) {
	d, err := d.resolve()
	if err != nil {
		return nil, err
	}
	var result *AIResult
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		p, e := s.preview(ctx, tx, d, nil, true, true)
		if e != nil {
			return e
		}
		if p.MissingTitle {
			return ErrAIMetadata
		}
		result = p.AI
		return nil
	})
	return result, err
}

func (s *Service) PreviewWithAI(ctx context.Context, d Discovery, ai bool) (discoveryPreview, error) {
	d, err := d.resolve()
	if err != nil {
		return discoveryPreview{}, err
	}
	var result discoveryPreview
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		result, err = s.preview(ctx, tx, d, nil, ai, false)
		return err
	})
	return result, err
}

// A live pass only uses its chosen Lookup. A cached batch may contain other
// apps, so filter on identity before reading a single metadata object.
func (s *Service) preview(ctx context.Context, tx pgx.Tx, d Discovery, lookupID *int64, ai, generate bool) (discoveryPreview, error) {
	p := discoveryPreview{TrackID: d.TrackID, Country: d.Country, Locale: d.Locale, Candidates: []candidate{}}
	var raw []byte
	var version *int64
	err := tx.QueryRow(ctx, `SELECT v.metadata,v.id FROM tracked_apps t
        LEFT JOIN LATERAL (
            SELECT o.version_id FROM app_observations o JOIN lookup_runs r ON r.attempt_id=o.attempt_id
            WHERE o.track_id=t.track_id AND o.country=$2 AND o.locale=$3 AND o.source='lookup'
                AND r.state='done' AND ($4::bigint IS NULL OR r.id=$4)
            ORDER BY o.received_at DESC,o.attempt_id DESC LIMIT 1
        ) latest ON true LEFT JOIN app_versions v ON v.id=latest.version_id
        WHERE t.track_id=$1 AND t.active`, d.TrackID, d.Country, d.Locale, lookupID).Scan(&raw, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, d.notTracked()
	}
	if err != nil {
		return p, err
	}
	var meta struct {
		Name        string          `json:"trackName"`
		Description json.RawMessage `json:"description"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &meta) != nil || strings.TrimSpace(meta.Name) == "" || !discoveryText(meta.Name) {
		p.MissingTitle = true
		return p, nil
	}
	p.Name = meta.Name
	// An absent or malformed optional field must not invalidate the title.
	var description string
	if json.Unmarshal(meta.Description, &description) == nil && usableDescription(description) {
		p.HasDescription = true
	} else {
		description = ""
	}
	if ai && version != nil {
		p.AI, err = s.aiRun(ctx, tx, d, *version, p.Name, description, generate || lookupID != nil, lookupID != nil)
		if err != nil || generate || p.AI.waiting() {
			return p, err
		}
	}
	terms, peers, err := d.discoveryInputs(ctx, tx, p.Name)
	if err != nil {
		return p, err
	}
	ranked := d.expandWithAI(p.Name, description, terms, peers, p.AI)
	var coverage string
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(month),'') FROM (`+completeReports+`) c WHERE country=$1`, d.Country).Scan(&coverage); err != nil {
		return p, err
	}
	for i := range ranked {
		c := &ranked[i]
		c.Coverage = coverage
		switch {
		case c.Score != nil:
			c.Status = "measured"
		case c.AdsRunID != 0:
			c.Status = "unscored"
		case coverage != "":
			c.Status = "not_listed"
		default:
			c.Status = "unknown"
		}
	}
	if len(ranked) == 0 {
		return p, nil
	}
	keys := make([]string, len(ranked))
	for i, v := range ranked {
		keys[i] = apple.KeywordKey(v.Term)
	}

	// An unrelated app's search does not consume this app's discovery slot.
	// Paused watches and explicit cancellations/failures require manual action.
	rows, err := tx.Query(ctx, `SELECT w.keyword_key FROM search_watches w
        WHERE w.country=$2 AND w.locale=$3 AND w.alias_of IS NULL AND w.keyword_key=ANY($4)
        AND ((w.interval_seconds>0 AND NOT w.active) OR EXISTS(
            SELECT FROM search_watches old JOIN search_runs r ON r.watch_id=old.id
            JOIN app_discovery_searches d ON d.run_id=r.id
            WHERE d.track_id=$1 AND coalesce(old.alias_of,old.id)=w.id)
            OR (SELECT r.state IN ('failed','invalid','cancelled') FROM search_runs r
                WHERE r.watch_id=w.id AND NOT EXISTS(SELECT FROM loop_requests o WHERE o.search_id=r.id AND o.shared_at IS NULL)
                ORDER BY r.scheduled_at DESC,r.id DESC LIMIT 1))`,
		d.TrackID, d.Country, d.Locale, keys)
	if err != nil {
		return p, err
	}
	skip := map[string]bool{}
	var key string
	if _, err = pgx.ForEachRow(rows, []any{&key}, func() error { skip[key] = true; return nil }); err != nil {
		return p, err
	}
	// A refreshed Turkish title or Ads match may change the shared spelling
	// of a previous discovery. Check only this target's local history.
	local := map[string]bool{}
	if d.Locale == "tr" {
		rows, err = tx.Query(ctx, `SELECT DISTINCT w.term FROM app_discovery_searches d
			JOIN search_runs r ON r.id=d.run_id JOIN search_watches w ON w.id=r.watch_id
			WHERE d.track_id=$1 AND w.country=$2 AND w.locale=$3`, d.TrackID, d.Country, d.Locale)
		if err != nil {
			return p, err
		}
		var term string
		if _, err = pgx.ForEachRow(rows, []any{&term}, func() error { local[d.candidateKey(term)] = true; return nil }); err != nil {
			return p, err
		}
	}
	for i, v := range ranked {
		if !skip[keys[i]] && (len(local) == 0 || !local[d.candidateKey(v.Term)]) {
			p.Candidates = append(p.Candidates, v)
		}
	}
	if p.AI != nil && p.AI.State == "done" {
		known, _, e := d.knownForAI(ctx, tx, p.AI)
		if e != nil {
			return p, e
		}
		p.Candidates = newAIOnly(p.Candidates, p.AI, known)
	}
	if lookupID != nil && len(p.Candidates) > 0 {
		if err := d.saveCandidates(ctx, tx, p.Candidates); err != nil {
			return p, err
		}
	}
	if d.Limit > 0 && len(p.Candidates) > d.Limit {
		p.Candidates = p.Candidates[:d.Limit]
	}
	return p, nil
}

// Acquire exactly the same canonical watch as manual Search, without altering
// recurrence or auto-Lookup. The receipt and quota remain shared across apps.
func (s *Service) addDiscovery(ctx context.Context, tx pgx.Tx, d Discovery, c candidate, requested string) (bool, error) {
	return s.addDiscoveryFor(ctx, tx, d, c, requested, "")
}
func (s *Service) addDiscoveryFor(ctx context.Context, tx pgx.Tx, d Discovery, c candidate, requested, operation string) (bool, error) {
	// Skip ineligible entries in plans saved by earlier versions.
	if len(c.Term) > 1024 || !apple.HasMinKeywordLength(c.Term) {
		return false, nil
	}
	q, err := (apple.Query{Term: c.Term, Country: d.Country, Locale: d.Locale}).Resolve()
	if err != nil {
		return false, err
	}
	id, err := insertWatch(ctx, tx, q, requested)
	if err != nil {
		return false, err
	}
	if id == 0 {
		err = tx.QueryRow(ctx, `SELECT id FROM search_watches
            WHERE keyword_key=$1 AND country=$2 AND locale=$3 AND alias_of IS NULL
            AND (interval_seconds=0 OR active) FOR UPDATE`, apple.KeywordKey(q.Term), d.Country, d.Locale).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		// Lowercasing may have merged two staged terms. Recheck both
		// history and cancellation while holding the canonical watch lock.
		var blocked bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (
           SELECT FROM search_watches w JOIN search_runs r ON r.watch_id=w.id
           JOIN app_discovery_searches d ON d.run_id=r.id
           WHERE coalesce(w.alias_of,w.id)=$1 AND d.track_id=$2
        ) OR coalesce((SELECT state IN ('failed','invalid','cancelled') FROM search_runs
            WHERE watch_id=$1 AND NOT EXISTS(SELECT FROM loop_requests o WHERE o.search_id=search_runs.id AND o.shared_at IS NULL)
            ORDER BY scheduled_at DESC,id DESC LIMIT 1),false)`, id, d.TrackID).Scan(&blocked)
		if err != nil {
			return false, err
		}
		if blocked {
			return false, nil
		}
	}
	t, err := s.enqueueDiscovery(ctx, tx, id, time.Now().UTC(), requested, q.Language)
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO app_discovery_searches(track_id,run_id,reason,ads_run_id,score)
        VALUES($1,$2,$3,nullif($4::bigint,0),$5)`, d.TrackID, t.RunID, c.Reason, c.AdsRunID, c.Score)
	if t.Shared {
		t.Source = "shared"
	}
	if err == nil && operation != "" {
		err = jobs.Link(ctx, tx, operation, "search", t.RunID, d.TrackID, t.Source)
	}
	if err == nil && c.Key != "" {
		_, err = tx.Exec(ctx, `UPDATE keyword_candidates SET run_id=$5 WHERE track_id=$1 AND country=$2 AND locale=$3 AND keyword_key=$4 AND run_id IS NULL`, d.TrackID, d.Country, d.Locale, c.Key, t.RunID)
	}
	return err == nil, err
}

func (d Discovery) discoveryInputs(ctx context.Context, tx pgx.Tx, name string) ([]popularityTerm, []peer, error) {
	// Keep a second observed month in scope when the newest report is partial.
	// Different Ads keys can compare equal in the selected locale. Present
	// the newest spelling first, including across partial monthly reports.
	rows, err := tx.Query(ctx, `SELECT term,score,genre,run_id,month FROM (
            SELECT DISTINCT ON(p.keyword_key) p.term,p.score,p.genre,p.run_id,p.month,h.received_at,h.attempt_id,p.row_number
            FROM ads_popularity p JOIN ads_runs a ON a.id=p.run_id AND a.state='done'
            JOIN http_responses h ON h.attempt_id=a.attempt_id
            WHERE p.country=$1 AND p.month IN (
                (SELECT DISTINCT month FROM ads_popularity WHERE country=$1 ORDER BY month DESC LIMIT 2)
                UNION SELECT month FROM (`+completeReports+`) coverage WHERE country=$1)
            ORDER BY p.keyword_key,p.month DESC,h.received_at DESC,h.attempt_id DESC,p.row_number
        ) latest ORDER BY month DESC,received_at DESC,attempt_id DESC,row_number`, d.Country)
	if err != nil {
		return nil, nil, err
	}
	terms, err := pgx.CollectRows(rows, pgx.RowToStructByPos[popularityTerm])
	if err != nil {
		return nil, nil, err
	}
	peers, err := d.archivedPeers(ctx, tx, name)
	if err != nil {
		return nil, nil, err
	}

	return terms, peers, nil
}
