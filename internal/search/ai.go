package search

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/openrouter"
)

const aiQueue = "discovery_ai"

type aiArgs struct {
	RunID int64 `json:"run_id"`
	Parse bool  `json:"parse"`
}

func (aiArgs) Kind() string { return aiQueue }

type aiWorker struct {
	river.WorkerDefaults[aiArgs]
	s *Service
}

func (w *aiWorker) Work(ctx context.Context, j *river.Job[aiArgs]) error {
	if j.Args.Parse {
		return w.s.parseAI(ctx, j.Args.RunID)
	}
	select {
	case <-archive.Draining(ctx):
		return river.JobSnooze(time.Second)
	default:
	}
	return w.s.fetchAI(ctx, j.Args.RunID)
}

type AIResult struct {
	RunID      int64    `json:"run_id,omitempty"`
	State      string   `json:"state"`
	Model      string   `json:"model,omitempty"`
	Error      string   `json:"error,omitempty"`
	Count      int      `json:"count"`
	RetryAfter int      `json:"retry_after,omitempty"`
	Terms      []string `json:"-"`
}

func (r *AIResult) waiting() bool {
	return r != nil && (r.State == "queued" || r.State == "fetching" || r.State == "processing")
}

// Read-only previews cannot enqueue. Callers that explicitly request a
// generation share one run with scheduled plans using the same metadata.
func (s *Service) aiRun(ctx context.Context, tx pgx.Tx, d Discovery, version int64, name, description string, enqueue, plan bool, common ...bool) (*AIResult, error) {
	r := &AIResult{State: "none"}
	if enqueue {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('ai:' || $1::bigint::text,0))", d.TrackID); err != nil {
			return nil, err
		}
	}
	var settingsAt time.Time
	err := tx.QueryRow(ctx, "SELECT model,updated_at FROM openrouter_settings WHERE id=1").Scan(&r.Model, &settingsAt)
	if errors.Is(err, pgx.ErrNoRows) || s.aiCipher == nil {
		if enqueue && !plan {
			return nil, ErrAISettings
		}
		return &AIResult{State: "disabled"}, nil
	}
	if err != nil {
		return nil, err
	}
	var stale bool
	err = tx.QueryRow(ctx, `SELECT id,state,error_code,terms,coalesce(received_at,started_at,created_at)<now()-interval '5 minutes',
 CASE WHEN state='failed' AND settings_at=$6 THEN greatest(0,ceil(extract(epoch FROM created_at+interval '1 minute'-now())))::integer ELSE 0 END
 FROM discovery_ai_runs WHERE track_id=$1 AND country=$2 AND locale=$3 AND version_id=$4 AND model=$5 AND suggestion_limit=$7
 AND (state NOT IN ('queued','failed') OR settings_at=$6)
 AND created_at>now()-interval '24 hours' ORDER BY created_at DESC,id DESC LIMIT 1`,
		d.TrackID, d.Country, d.Locale, version, r.Model, settingsAt, openrouter.MaxSuggestions).Scan(&r.RunID, &r.State, &r.Error, &r.Terms, &stale, &r.RetryAfter)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if r.waiting() && stale {
		// A delayed parser already has an archived response. Recover it locally
		// instead of allowing the manual retry path to bill a second request.
		if enqueue && r.State == "processing" {
			if err = parseAITx(ctx, tx, r.RunID); err != nil {
				return nil, err
			}
			err = tx.QueryRow(ctx, "SELECT state,error_code,terms FROM discovery_ai_runs WHERE id=$1", r.RunID).Scan(&r.State, &r.Error, &r.Terms)
			r.Count = len(r.Terms)
			return r, err
		}
		if enqueue {
			tag, e := tx.Exec(ctx, `UPDATE discovery_ai_runs SET state='failed',error_code='timeout' WHERE id=$1 AND state=$2`, r.RunID, r.State)
			if e != nil || tag.RowsAffected() == 0 {
				return r, e
			}
		}
		r.State, r.Error = "failed", "timeout"
	}
	r.Count = len(r.Terms)
	if !enqueue || (r.RunID != 0 && !(r.State == "failed" && !plan && r.RetryAfter == 0)) {
		return r, nil
	}

	// Only metadata, known terms for this app and local ranking context.
	in := openrouter.Input{Country: d.Country, Locale: d.Locale, Title: name}
	clean := []rune(descriptionLink.ReplaceAllString(description, " "))
	in.Description = string(clean[:min(len(clean), 3600)])
	known, ranked, err := d.knownForAI(ctx, tx, nil)
	if err != nil {
		return nil, err
	}
	ads, peers, err := d.discoveryInputs(ctx, tx, name)
	if err != nil {
		return nil, err
	}
	// Include unpersisted predictions from the full local algorithm, even
	// when the user only previews or scans a small page of results.
	for _, c := range d.expand(name, description, ads, peers) {
		known[d.candidateKey(c.Term)] = c.Term
	}
	if len(common) > 0 && common[0] {
		in.Country = ""
		ranked = nil
	}
	in.Ranked = ranked
	in.Exclude = make([]string, 0, len(known))
	for _, term := range known {
		in.Exclude = append(in.Exclude, term)
	}
	sort.Strings(in.Exclude)
	body, err := openrouter.Request(r.Model, in)
	if err != nil {
		return nil, err
	}
	r.State, r.Error, r.Count, r.Terms = "queued", "", 0, nil
	err = tx.QueryRow(ctx, `INSERT INTO discovery_ai_runs(track_id,country,locale,version_id,model,settings_at,request_body,from_plan,suggestion_limit)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, d.TrackID, d.Country, d.Locale, version, r.Model, settingsAt, body, plan, openrouter.MaxSuggestions).Scan(&r.RunID)
	if err != nil {
		return nil, err
	}
	_, err = s.jobs.InsertTx(ctx, tx, aiArgs{RunID: r.RunID}, &river.InsertOpts{Queue: aiQueue, MaxAttempts: 3})
	return r, err
}

// Claim once: retrying a job after a crash must never repeat a billed call.
func (s *Service) fetchAI(ctx context.Context, id int64) error {
	if path := os.Getenv("FINDASO_DISK_REPORT"); path != "" {
		if _, err := archive.FreeMiB(path); err != nil {
			return river.JobSnooze(time.Minute)
		}
	}
	var request, sealed []byte
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var parked bool
		if _, err := tx.Exec(ctx, "SELECT singleton FROM loop_settings FOR SHARE"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM discovery_generations g JOIN discoveries d ON d.id=g.discovery_id
 JOIN discovery_ai_runs a ON a.id=g.ai_id WHERE a.id=$1 AND a.state='queued' AND a.started_at IS NULL AND d.state='paused')`, id).Scan(&parked); err != nil {
			return err
		}
		if parked {
			return river.JobSnooze(time.Minute)
		}
		// Recheck a concurrent update or deletion of the credentials even
		// when this worker first had to wait on the queued run's row lock.
		err := tx.QueryRow(ctx, `SELECT a.request_body,c.api_key
 FROM discovery_ai_runs a,openrouter_settings c,tracked_apps t
 WHERE a.id=$1 AND a.state='queued' AND (a.created_at>now()-interval '5 minutes' OR EXISTS(SELECT FROM discovery_generations g WHERE g.ai_id=a.id))
 AND c.id=1 AND a.model=c.model AND a.settings_at=c.updated_at
 AND t.track_id=a.track_id AND t.active AND (NOT a.from_plan OR EXISTS(
 SELECT FROM discovery_generations g JOIN discoveries d ON d.id=g.discovery_id
 WHERE g.ai_id=a.id AND d.state IN ('running','waiting') AND d.ai_settings_at=c.updated_at FOR SHARE OF d) OR EXISTS(
 SELECT FROM app_discovery_plans p WHERE p.track_id=a.track_id AND p.country=a.country AND p.locale=a.locale AND p.use_ai AND p.mode<>'off'))
 FOR UPDATE OF a FOR SHARE OF c`, id).Scan(&request, &sealed)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE discovery_ai_runs SET state='fetching',started_at=clock_timestamp() WHERE id=$1", id); err != nil {
			return err
		}
		// A shutdown while waiting for the row must not claim a billed call.
		select {
		case <-archive.Draining(ctx):
			return river.JobSnooze(time.Second)
		default:
			return nil
		}
	})
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = s.pool.Exec(ctx, `UPDATE discovery_ai_runs SET state='failed',error_code='cancelled' WHERE id=$1 AND state='queued'`, id)
		return err
	}
	if err != nil {
		return err
	}
	response := openrouter.Response{Error: "credentials"}
	if s.aiCipher != nil {
		if key, e := s.aiCipher.Open(nil, nil, sealed, []byte("openrouter_settings")); e == nil {
			response = s.aiClient.Generate(ctx, string(key), request)
		}
	}
	// Archive first, then parse via a separate River job. Only local writes
	// may be retried, including during graceful shutdown.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer cancel()
	state := "processing"
	if response.Error != "" {
		state = "failed"
	}
	for attempt := 0; attempt < 3; attempt++ {
		err = pgx.BeginFunc(save, s.pool, func(tx pgx.Tx) error {
			tag, e := tx.Exec(save, `UPDATE discovery_ai_runs SET state=$2,received_at=clock_timestamp(),http_status=$3,response_body=$4,error_code=$5 WHERE id=$1 AND state='fetching'`, id, state, response.Status, response.Body, response.Error)
			if e != nil || tag.RowsAffected() == 0 || state == "failed" {
				return e
			}
			_, e = s.jobs.InsertTx(save, tx, aiArgs{RunID: id, Parse: true}, &river.InsertOpts{Queue: aiQueue})
			return e
		})
		if err == nil || save.Err() != nil {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	return err
}

func (s *Service) parseAI(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return parseAITx(ctx, tx, id) })
}

func parseAITx(ctx context.Context, tx pgx.Tx, id int64) error {
	var d Discovery
	var raw, request []byte
	err := tx.QueryRow(ctx, "SELECT track_id,country,locale,request_body,response_body FROM discovery_ai_runs WHERE id=$1 AND state='processing' FOR UPDATE", id).Scan(&d.TrackID, &d.Country, &d.Locale, &request, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Check both the original list and any terms discovered while waiting.
	keys, _, err := d.knownForAI(ctx, tx, nil)
	if err != nil {
		return err
	}
	excluded, err := openrouter.Exclusions(request)
	if err != nil {
		return err
	}
	for _, term := range excluded {
		keys[d.candidateKey(term)] = term
	}
	values, err := openrouter.Parse(raw)
	state, code := "done", ""
	terms := aiTerms(d.Locale, values, keys)
	if err != nil {
		state, code = "failed", "format"
	}
	_, err = tx.Exec(ctx, "UPDATE discovery_ai_runs SET state=$2,error_code=$3,terms=$4 WHERE id=$1 AND state='processing'", id, state, code, terms)
	return err
}

func aiTerms(locale string, values []string, keys map[string]string) []string {
	out := []string{}

	for _, v := range values {
		if !discoveryText(v) || strings.Contains(v, "://") || strings.Contains(v, "www.") {
			continue
		}
		words := strings.Fields(v)
		if len(words) == 0 || len(words) > 6 {
			continue
		}
		term := apple.LowerKeyword(strings.Join(words, " "), locale)
		if !apple.HasMinKeywordLength(term) || utf8.RuneCountInString(term) > 80 || !strings.ContainsFunc(term, unicode.IsLetter) || strings.ContainsFunc(term, func(r rune) bool {
			return !(unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || strings.ContainsRune(" -'’&+", r))
		}) {
			continue
		}
		key := apple.KeywordKey(term)
		if _, exists := keys[key]; exists {
			continue
		}
		out = append(out, term)
		keys[key] = term
		if len(out) == openrouter.MaxSuggestions {
			break
		}
	}
	return out
}

// Exclude terms already linked to this app in any market. Store-wide Ads
// lists or other apps' unrelated searches are not app-specific knowledge.
// Only rankings in the requested storefront are positive examples.
func (d Discovery) knownForAI(ctx context.Context, tx pgx.Tx, current *AIResult) (map[string]string, []string, error) {
	// When redisplaying a cached generation, its own unscanned candidates
	// are still eligible. Other generations and actual searches take priority.
	var currentID int64
	var source string
	if current != nil {
		currentID = current.RunID
		source = fmt.Sprintf("ai:%s #%d", current.Model, currentID)
	}
	rows, err := tx.Query(ctx, `WITH linked AS (
 SELECT run_id,false AS ranked FROM app_discovery_searches WHERE track_id=$1
 UNION ALL SELECT run_id,position<=50 FROM search_results WHERE track_id=$1
 ), terms AS (
 SELECT w.term, l.ranked AND w.country=$2 AND w.locale=$3 AS ranked
 FROM linked l JOIN search_runs r ON r.id=l.run_id JOIN search_watches w ON w.id=r.watch_id
 UNION ALL SELECT term,false FROM discovery_terms WHERE app=$1 AND source<>'ai'
 UNION ALL SELECT term,false FROM keyword_candidates WHERE track_id=$1 AND ($4::bigint=0 OR NOT (current_sources ? $5))
 UNION ALL SELECT unnest(terms),false FROM discovery_ai_runs WHERE track_id=$1 AND state='done' AND id<>$4
 )
 SELECT term,bool_or(ranked) FROM terms GROUP BY term ORDER BY term`, d.TrackID, d.Country, d.Locale, currentID, source)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	known := map[string]string{}
	ranked := []string{}
	for rows.Next() {
		var term string
		var good bool
		if err := rows.Scan(&term, &good); err != nil {
			return nil, nil, err
		}
		term = apple.LowerKeyword(strings.Join(strings.Fields(term), " "), d.Locale)
		if term == "" {
			continue
		}
		known[d.candidateKey(term)] = term
		if good && len(ranked) < 40 {
			ranked = append(ranked, term)
		}
	}
	return known, ranked, rows.Err()
}
