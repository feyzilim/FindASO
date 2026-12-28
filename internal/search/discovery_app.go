package search

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"findaso/internal/apple"
	"findaso/internal/catalog"
	"github.com/jackc/pgx/v5"
)

// Preserve textual order within each field. The generator's normal depth
// barrier must not force title pairs to wait behind a long description.
func priorityTerms(g *LoopGenerator) []pooledTerm {
	var out []pooledTerm
	seen := map[string]bool{}
	for priority, spec := range [][2]int{{0, 1}, {1, 1}, {0, 2}, {1, 2}, {0, 3}, {2, 1}} {
		for _, r := range g.runs {
			if r.field != spec[0] {
				continue
			}
			for i := 0; i+spec[1] <= len(r.ids); i++ {
				ids := r.ids[i : i+spec[1]]
				if !g.fits(ids) {
					continue
				}
				key := g.render(ids, false)
				if seen[key] || !apple.HasMinKeywordLength(key) {
					continue
				}
				seen[key] = true
				t := pooledTerm{Term: g.render(ids, true), Source: loopFields[r.field], Priority: priority + 1}
				for _, id := range ids {
					t.Words = append(t.Words, g.vocab[id].text)
				}
				out = append(out, t)
			}
		}
	}
	return out
}

func readCurrentSubtitle(ctx context.Context, tx pgx.Tx, a catalog.LoopCheck, id *int64, subtitle *string) error {
	return tx.QueryRow(ctx, `SELECT q.id,s.subtitle FROM subtitle_requests q JOIN app_subtitles s ON s.request_id=q.id
   WHERE q.track_id=$1 AND q.country=$2 AND q.locale=$3 AND q.title=$4 AND q.version=$5
   AND (s.observed_at,s.attempt_id)>=($6,$7) ORDER BY s.observed_at DESC,s.attempt_id DESC LIMIT 1`,
		a.Page.ID, a.Page.Country, a.Page.Locale, a.Page.Title, a.Version, a.IdentitySince, a.IdentityStart).Scan(id, subtitle)
}

type KeywordSuggestions struct {
	Name     string   `json:"name"`
	Title    []string `json:"title"`
	Subtitle []string `json:"subtitle"`
}

// KeywordSuggestions uses exactly the current storefront and title/version
// period. Opening the guide never queues additional metadata or model calls.
func (s *Service) KeywordSuggestions(ctx context.Context, q apple.LookupQuery) (KeywordSuggestions, error) {
	out := KeywordSuggestions{Title: []string{}, Subtitle: []string{}}
	q, err := q.Resolve()
	if err != nil {
		return out, err
	}
	var src LoopApp
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		apps, err := catalog.InspectLoop(ctx, tx, []string{q.Country}, []string{q.Locale}, q.IDs[:1])
		if err != nil || len(apps) == 0 || apps[0].Page.Title == "" {
			return err
		}
		a := apps[0]
		src = LoopApp{ID: a.Page.ID, Title: a.Page.Title}
		var id int64
		err = readCurrentSubtitle(ctx, tx, a, &id, &src.Subtitle)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil || src.Title == "" {
		return out, err
	}
	out.Name = src.Title
	g, err := NewLoopGenerator(LoopInput{Country: q.Country, Locale: q.Locale, Apps: []LoopApp{src}})
	if err != nil {
		return out, err
	}
	for _, v := range priorityTerms(g) {
		if v.Source == "title" && len(out.Title) < 3 {
			out.Title = append(out.Title, v.Term)
		}
		if v.Source == "subtitle" && len(out.Subtitle) < 3 {
			out.Subtitle = append(out.Subtitle, v.Term)
		}
	}
	return out, nil
}

func (v *discoveryVisit) publish(ctx context.Context, tx pgx.Tx, terms []pooledTerm, origin int64) error {
	b := &pgx.Batch{}
	for _, t := range terms {
		b.Queue(poolInsert, v.app, v.locale, apple.KeywordKey(t.Term), t.Term, t.Words, t.Source, t.Priority, v.country, origin)
	}
	if b.Len() == 0 {
		return nil
	}
	return tx.SendBatch(ctx, b).Close()
}

func (s *Service) appVisit(ctx context.Context, tx pgx.Tx, v *discoveryVisit) (string, int, error) {
	// While consuming the same ten-slot visit, reuse its materialized
	// metadata. Pending lookups and subtitles never take this fast path.
	if v.count > 0 && v.digest != "" && v.phase != "metadata" && v.phase != "ai" {
		if phase, e := s.priorityPage(ctx, tx, v, 6); e != nil || phase != "" {
			return phase, 0, e
		}
	}
	apps, err := catalog.InspectLoop(ctx, tx, []string{v.country}, []string{v.locale}, []int64{v.app})
	if err != nil {
		return "", 0, err
	}
	var a catalog.LoopCheck
	if len(apps) > 0 {
		a = apps[0]
	}
	waiting := false
	if a.LookupAttempt == 0 && s.Catalog != nil {
		var ready bool
		if err = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM lookup_runs WHERE id=$1 AND $2=ANY(ids) AND state IN ('queued','processing'))`, v.lookup, v.app).Scan(&ready); err != nil {
			return "", 0, err
		}
		if ready {
			var full bool
			if err := tx.QueryRow(ctx, "SELECT count(*)>=4 FROM loop_active_waiting").Scan(&full); err != nil || full {
				return "metadata", 0, err
			}
			tickets, e := s.Catalog.LoopLookups(ctx, tx, v.country, v.locale, []int64{v.app})
			if e != nil {
				return "", 0, e
			}
			if len(tickets) > 0 {
				v.lookup = tickets[0].RunID
				waiting = tickets[0].Source == "queued"
			}
		} else {
			waiting = true
		}
	}
	var subtitle string
	if a.Page.Title != "" && a.Page.URL() != "" {
		err = readCurrentSubtitle(ctx, tx, a, &v.subtitle, &subtitle)
		if errors.Is(err, pgx.ErrNoRows) {
			var created bool
			v.subtitle, created, err = catalog.RequestLoopSubtitle(ctx, tx, a.Page, a.Version, &a.IdentitySince)
			if err == nil && created {
				err = s.subtitleJob(ctx, tx, v.subtitle, false)
			}
			if err == nil {
				err = tx.QueryRow(ctx, "SELECT $2 OR state IN ('queued','processing') FROM subtitle_requests WHERE id=$1", v.subtitle, waiting).Scan(&waiting)
			}
		}
		if err != nil {
			return "", 0, err
		}
	}
	src := LoopApp{ID: v.app, Title: a.Page.Title, Subtitle: subtitle, Description: descriptionLink.ReplaceAllString(a.Description, " ")}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(src.Title+"\x00"+src.Subtitle+"\x00"+src.Description)))
	var cursor string
	var done bool
	// Use the first country for this localization to keep the generator
	// fingerprint identical across storefronts. No observations enter it.
	build := func() (*LoopGenerator, error) {
		var country string
		if err := tx.QueryRow(ctx, "SELECT country FROM discovery_order WHERE locale=$1 ORDER BY ordinal LIMIT 1", v.locale).Scan(&country); err != nil {
			return nil, err
		}
		return NewLoopGenerator(LoopInput{Country: country, Locale: v.locale, Apps: []LoopApp{src}})
	}
	if src.Title != "" {
		v.digest = digest
		err = tx.QueryRow(ctx, "SELECT cursor,done FROM discovery_texts WHERE app=$1 AND locale=$2 AND digest=$3 FOR UPDATE", v.app, v.locale, digest).Scan(&cursor, &done)
		if errors.Is(err, pgx.ErrNoRows) {
			g, e := build()
			if e != nil {
				return "", 0, e
			}
			if err = v.publish(ctx, tx, priorityTerms(g), a.Source); err != nil {
				return "", 0, err
			}
			_, err = tx.Exec(ctx, "INSERT INTO discovery_texts(app,locale,digest) VALUES($1,$2,$3)", v.app, v.locale, digest)
		}
		if err != nil {
			return "", 0, err
		}
	}
	if waiting || src.Title == "" {
		v.digest = ""
	}
	hi := 6
	if waiting {
		hi = 1
	}
	if phase, e := s.priorityPage(ctx, tx, v, hi); e != nil || phase != "" {
		return phase, 0, e
	}
	if waiting {
		var delayed bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM lookup_runs WHERE id=$1 AND retry_at>now()+interval '5 seconds'
  UNION ALL SELECT FROM subtitle_requests WHERE id=$2 AND retry_at>now()+interval '5 seconds')`, v.lookup, v.subtitle).Scan(&delayed); err != nil {
			return "", 0, err
		}
		if delayed {
			return "metadata", 5, nil
		}
		return "metadata", 0, nil
	}
	if src.Title == "" {
		return "metadata", 60, nil
	}
	if v.aiAt != nil {
		pending, e := s.discoveryAI(ctx, tx, v, a, src)
		if e != nil || pending {
			return "ai", 2, e
		}
	}
	minPriority := 8
	if v.aiAt != nil {
		minPriority = 7
	}
	term, e := v.nextTerm(ctx, tx, minPriority, 8)
	if e != nil {
		return "", 0, e
	}
	if term.ID != 0 {
		_, err = v.offer(ctx, tx, s, term)
		return term.Source, 0, err
	}
	if done {
		return "waiting", 30, nil
	}
	g, err := build()
	if err != nil {
		return "", 0, err
	}
	batch, err := g.next(ctx, cursor, 100, 5000, 50*time.Millisecond, true)
	if err != nil {
		return "", 0, err
	}
	var terms []pooledTerm
	for _, c := range batch.Candidates {
		terms = append(terms, pooledTerm{Term: c.Term, Words: c.Words, Source: c.Source, Priority: 8})
	}
	if err = v.publish(ctx, tx, terms, a.Source); err != nil {
		return "", 0, err
	}
	_, err = tx.Exec(ctx, "UPDATE discovery_texts SET cursor=$4,done=$5 WHERE app=$1 AND locale=$2 AND digest=$3", v.app, v.locale, digest, batch.Cursor, batch.Done)
	return "preparing", 0, err
}

// One generation per app, localized text and model, even after a restart
// or an ambiguous transport failure. Do not inherit a legacy approval.
func (s *Service) discoveryAI(ctx context.Context, tx pgx.Tx, v *discoveryVisit, a catalog.LoopCheck, src LoopApp) (bool, error) {
	var model string
	var version int64
	err := tx.QueryRow(ctx, `SELECT c.model,o.version_id FROM openrouter_settings c JOIN app_observations o ON o.track_id=$1 AND o.attempt_id=$2
 WHERE c.updated_at=$3 AND o.version_id IS NOT NULL FOR SHARE OF c`, v.app, a.Source, v.aiAt).Scan(&model, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var r AIResult
	var published bool
	var owner int64
	err = tx.QueryRow(ctx, `SELECT a.id,a.state,a.terms,g.published,g.discovery_id FROM discovery_generations g JOIN discovery_ai_runs a ON a.id=g.ai_id
 WHERE g.app=$1 AND g.locale=$2 AND g.digest=$3 AND g.model=$4`, v.app, v.locale, v.digest, model).Scan(&r.RunID, &r.State, &r.Terms, &published, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		d := Discovery{TrackID: v.app, Country: v.country, Locale: v.locale}
		ai, e := s.aiRun(ctx, tx, d, version, src.Title+" "+src.Subtitle, src.Description, true, true, true)
		if e != nil || ai.RunID == 0 {
			return false, e
		}
		r = *ai
		owner = v.id
		_, err = tx.Exec(ctx, `INSERT INTO discovery_generations(app,locale,digest,model,ai_id,discovery_id) VALUES($1,$2,$3,$4,$5,$6)`, v.app, v.locale, v.digest, model, r.RunID, v.id)
	}
	if err != nil {
		return false, err
	}
	if published {
		return false, nil
	}
	if r.State == "queued" && owner != v.id {
		// Only an equivalent, newly authorized request can take over unsent work.
		tag, e := tx.Exec(ctx, `UPDATE discovery_generations g SET discovery_id=$2 FROM discovery_ai_runs a
    WHERE g.ai_id=$1 AND a.id=g.ai_id AND a.state='queued' AND a.started_at IS NULL AND a.settings_at=$3`, r.RunID, v.id, v.aiAt)
		return tag.RowsAffected() > 0, e
	}
	if r.waiting() {
		if r.State == "processing" {
			return true, parseAITx(ctx, tx, r.RunID)
		}
		tag, e := tx.Exec(ctx, `UPDATE discovery_ai_runs SET state='failed',error_code='timeout' WHERE id=$1 AND state='fetching'
    AND coalesce(started_at,created_at)<now()-interval '5 minutes'`, r.RunID)
		return tag.RowsAffected() == 0, e
	}
	if r.State != "done" {
		return false, nil
	}
	var terms []pooledTerm
	for _, term := range r.Terms {
		if utf8.RuneCountInString(term) <= loopChars {
			terms = append(terms, pooledTerm{Term: term, Words: strings.Fields(term), Source: "ai", Priority: 7})
		}
	}
	if err = v.publish(ctx, tx, terms, r.RunID); err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, "UPDATE discovery_generations SET published=true WHERE ai_id=$1", r.RunID)
	return false, err
}

// A bounded scan through archived terms. No new call may overtake a
// pending shorter term, and archive hits do not consume a market slot.
func (s *Service) priorityPage(ctx context.Context, tx pgx.Tx, v *discoveryVisit, hi int) (string, error) {
	for range 20 {
		term, e := v.nextTerm(ctx, tx, 1, hi)
		if e != nil {
			return "", e
		}
		if term.ID == 0 {
			return "", nil
		}
		fresh, e := v.offer(ctx, tx, s, term)
		if e != nil || fresh {
			return term.Source, e
		}
		var active bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM discovery_hits h JOIN search_runs r ON r.id=h.run_id WHERE h.discovery_id=$1
   AND h.country=$2 AND h.locale=$3 AND h.pass=$4 AND r.state IN ('queued','processing'))`, v.id, v.country, v.locale, v.pass).Scan(&active); e != nil || active {
			return term.Source, e
		}
	}
	return "preparing", nil
}
