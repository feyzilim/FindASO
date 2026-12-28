package search

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"findaso/internal/apple"
	"github.com/jackc/pgx/v5"
)

type measurement struct {
	id                    int64
	term, country, locale string
	at                    time.Time
	rivals                []contender
}

// Decode optional fields independently. A bad rating must not invalidate the
// ranked list or be treated as zero. Original values remain in app_versions.
func (a *contender) fields(raw []byte, m measurement) {
	var data map[string]json.RawMessage
	if json.Unmarshal(raw, &data) != nil {
		return
	}
	str := func(k string) string {
		var v string
		if json.Unmarshal(data[k], &v) != nil || len(v) > 2048 {
			return ""
		}
		return clean(v)
	}
	if json.Unmarshal(data["userRatingCount"], &a.Count) != nil || a.Count != nil && *a.Count < 0 {
		a.Count = nil
	}
	if json.Unmarshal(data["averageUserRating"], &a.Stars) != nil || a.Stars != nil && (*a.Stars < 1 || *a.Stars > 5) {
		a.Stars = nil
	}
	a.Released, a.Updated = str("releaseDate"), str("currentVersionReleaseDate")
	if published, err := time.Parse(time.RFC3339, a.Released); err == nil && !published.After(m.at) {
		days := int(m.at.Sub(published) / (24 * time.Hour))
		a.Age = &days
	}
	a.version = str("version")
	q := words(m.term, m.locale)
	_, a.Category = phrase(q, words(str("primaryGenreName"), m.locale))
	_, a.Developer = phrase(q, words(str("artistName"), m.locale))
	a.page = apple.ProductPage{ID: a.ID, Country: m.country, Locale: m.locale, Title: a.Name, Link: str("trackViewUrl")}
}

func readMeasurement(ctx context.Context, tx pgx.Tx, id int64) (measurement, error) {
	m := measurement{id: id, rivals: []contender{}}
	var attempt int64
	err := tx.QueryRow(ctx, `SELECT w.term,w.country,coalesce(w.locale,''),h.received_at,h.attempt_id
        FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
        JOIN http_responses h ON h.attempt_id=r.attempt_id WHERE r.id=$1 AND r.state='done'`, id).
		Scan(&m.term, &m.country, &m.locale, &m.at, &attempt)
	if err != nil {
		return m, err
	}
	rows, err := tx.Query(ctx, `SELECT s.track_id,s.position,s.name,v.metadata
        FROM search_results s LEFT JOIN app_observations o ON o.attempt_id=$2 AND o.track_id=s.track_id
        LEFT JOIN app_versions v ON v.id=o.version_id WHERE s.run_id=$1 AND s.position<=11 ORDER BY s.position`, id, attempt)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var a contender
		var raw []byte
		if err := rows.Scan(&a.ID, &a.Position, &a.Name, &raw); err != nil {
			return m, err
		}
		a.fields(raw, m)
		m.rivals = append(m.rivals, a)
	}
	if err = rows.Err(); err != nil {
		return m, err
	}
	// Reuse only an observation already available at the time, or a later
	// one explicitly requested for this run. Never backdate a page.
	rows, err = tx.Query(ctx, `SELECT q.track_id,q.title,q.version,s.subtitle,s.observed_at,s.attempt_id
        FROM search_results z JOIN subtitle_requests q ON q.track_id=z.track_id
        JOIN app_subtitles s ON s.request_id=q.id
        WHERE z.run_id=$1 AND z.position<=11 AND q.country=$2 AND q.locale=$3
        AND s.observed_at BETWEEN $4::timestamptz-interval '24 hours' AND $4::timestamptz+interval '24 hours'
        AND (s.observed_at<=$4 OR EXISTS (SELECT FROM search_subtitles WHERE run_id=$1 AND request_id=q.id))
        ORDER BY s.observed_at,s.attempt_id`, id, m.country, m.locale, m.at)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var track, source int64
		var name, version, sub string
		var at time.Time
		if err = rows.Scan(&track, &name, &version, &sub, &at, &source); err != nil {
			return m, err
		}
		for i := range m.rivals {
			a := &m.rivals[i]
			if a.ID == track && a.Name == name && a.version == version {
				a.Subtitle, a.SubtitleAt, a.Attempt = &sub, &at, &source
			}
		}
	}
	return m, rows.Err()
}

func recordDifficulty(ctx context.Context, tx pgx.Tx, id int64) error {
	m, err := readMeasurement(ctx, tx, id)
	if err != nil {
		return err
	}
	variants, err := m.variants(ctx, tx)
	if err != nil {
		return err
	}
	a := analyze(m.term, m.locale, m.rivals, variants)
	_, err = tx.Exec(ctx, `INSERT INTO search_difficulty(run_id,formula,difficulty,difficulty_max,top1_difficulty,top1_max,evidence)
        SELECT $1,$2,$3,$4,$5,$6,$7::jsonb WHERE $7::jsonb IS DISTINCT FROM
          (SELECT evidence FROM search_difficulty WHERE run_id=$1 AND formula=$2 ORDER BY id DESC LIMIT 1)`,
		id, formula, a.Difficulty, a.Max, a.First, a.FirstMax, a)
	return err
}

// A durable local work list isolates optional analytics from ingestion. Process
// in queue order, including the migration backlog. No HTTP on this path.
func (s *Service) scoreNext(ctx context.Context) error {
	var id int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `DELETE FROM difficulty_pending WHERE run_id=(
            SELECT run_id FROM difficulty_pending WHERE due_at<=now() ORDER BY due_at,run_id LIMIT 1 FOR UPDATE SKIP LOCKED)
            RETURNING run_id`).Scan(&id)
		if err != nil {
			return err
		}
		return recordDifficulty(ctx, tx, id)
	})
	if err != nil && id != 0 && ctx.Err() != context.Canceled {
		// One malformed legacy observation must not block the entire backlog.
		retry, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, reschedule := s.pool.Exec(retry, "UPDATE difficulty_pending SET due_at=now()+interval '5 minutes' WHERE run_id=$1", id)
		return errors.Join(err, reschedule)
	}
	return err
}

func (s *Service) scoreLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	for ctx.Err() == nil {
		step, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := s.scoreNext(step)
		cancel()
		if err == nil {
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			slog.Error("difficulty", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

const difficultyJoin = ` LEFT JOIN LATERAL (
    SELECT d.* FROM search_difficulty d WHERE d.run_id=r.id AND d.formula=2 ORDER BY d.id DESC LIMIT 1
) kd ON true `

const difficultyFields = `kd.difficulty_score,kd.difficulty,kd.difficulty_max,kd.top1_difficulty,kd.top1_max`

// Conservative opportunity uses the upper end of the range. Missing
// popularity never becomes a made-up score or a low-volume signal.
const opportunity = `round(pop.score * (100-kd.difficulty_max) / 100.0)::int`

const difficultyDetail = `
    'difficulty_score',kd.difficulty_score,'difficulty',kd.evidence,'formula',kd.formula,'scored_at',kd.created_at,
    'popularity_score',pop.score,'opportunity',` + opportunity + `,
    'scoring',EXISTS(SELECT FROM difficulty_pending WHERE run_id=r.id),
    'subtitle_window',h.received_at>clock_timestamp()-interval '24 hours',
    'subtitle_jobs',(SELECT json_build_object(
        'pending',count(*) FILTER(WHERE q.state IN ('queued','processing')),
        'unavailable',count(*) FILTER(WHERE q.state IN ('invalid','failed')),
        'total',count(*))
        FROM search_subtitles l JOIN subtitle_requests q ON q.id=l.request_id WHERE l.run_id=r.id),`
