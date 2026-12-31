package ads

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

// The stored session lets the service ask for keyword popularity without a
// command. It is the only credential FindASO keeps. It is encrypted with a
// key derived from a secret held outside the database, is never returned by
// any read, and is used for nothing but apple.AdsKeywordsURL.

var (
	ErrNoSessionKey   = errors.New("ads session storage is not configured")
	ErrNoSession      = errors.New("no saved ads session")
	ErrBadSession     = errors.New("invalid ads session")
	errSessionChanged = errors.New("ads session claim is no longer current")
)

const (
	sessionBusy  = time.Minute      // local work check and minimum batch spacing
	sessionRetry = 5 * time.Minute  // active session, retryable error
	sessionIdle  = 10 * time.Minute // refresh one old score after this much inactivity
	sessionHold  = 10 * time.Minute // claim that survives a killed process
)

// SetSessionKey enables session storage. Without it the panel can show that
// storage is unavailable, and commands with a piped cookie still work.
func (s *Service) SetSessionKey(secret []byte) {
	// A short secret could be guessed offline from a database dump.
	if len(secret) < 32 {
		return
	}
	key := sha256.Sum256(append([]byte("openaso ads session v1\n"), secret...))
	s.sessionKey = key[:]
}

func (s *Service) sessionCipher() (cipher.AEAD, error) {
	if len(s.sessionKey) == 0 {
		return nil, ErrNoSessionKey
	}
	block, err := aes.NewCipher(s.sessionKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *Service) seal(cookie string) ([]byte, error) {
	aead, err := s.sessionCipher()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, []byte(cookie), []byte("ads_session")), nil
}

func (s *Service) open(sealed []byte) (string, error) {
	aead, err := s.sessionCipher()
	if err != nil {
		return "", err
	}
	if len(sealed) < aead.NonceSize() {
		return "", errors.New("stored ads session is unreadable")
	}
	plain, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], []byte("ads_session"))
	if err != nil {
		return "", errors.New("stored ads session is unreadable")
	}
	return string(plain), nil
}

// Session is everything a reader may learn. It has no cookie field.
type Session struct {
	// State is none, active or expired.
	State     string     `json:"state"`
	Storage   bool       `json:"storage"`
	AppID     *int64     `json:"app_id"`
	SavedAt   *time.Time `json:"saved_at"`
	CheckedAt *time.Time `json:"checked_at"`
	ExpiredAt *time.Time `json:"expired_at"`
	NextAt    *time.Time `json:"next_at"`
	LastRunID *int64     `json:"last_run_id"`
	// LastError is one of a fixed set of codes, never Apple's text.
	LastError            string          `json:"last_error"`
	Health               string          `json:"health"`
	AgeSeconds           int64           `json:"age_seconds"`
	Failures             int             `json:"failures"`
	HTML503s             int             `json:"html_503s"`
	MeasurementMinutes   int             `json:"measurement_minutes"`
	MeasurementStartedAt *time.Time      `json:"measurement_started_at"`
	History              json.RawMessage `json:"history"`
}

func (s *Service) SessionStatus(ctx context.Context) (Session, error) {
	v := Session{State: "none", Health: "none", Storage: len(s.sessionKey) != 0, History: json.RawMessage("[]")}
	// Timed samples stay visible after a busy queue pushes them out of the
	// recent calls. Only these fixed fields can be shown to a reader.
	err := s.pool.QueryRow(ctx, `SELECT s.state,app_id,saved_at,checked_at,expired_at,
		CASE WHEN s.state='active' THEN next_at END,last_run_id,last_error,
		greatest(0,floor(extract(epoch from now()-saved_at)))::bigint,
		CASE WHEN health_run_id=last_run_id THEN failures ELSE 0 END,
		CASE WHEN health_run_id=last_run_id THEN html_503s ELSE 0 END,
		s.measurement_minutes,measurement_started_at,
		(SELECT coalesce(json_agg(x ORDER BY x.run_id DESC),'[]'::json) FROM (
			SELECT r.id run_id,a.started_at,h.status AS http_status,r.row_count,
				jsonb_array_length(r.query->'terms') terms,r.session_probe AS probe,r.measurement_minutes,
				floor(extract(epoch from a.started_at-r.session_success_at))::bigint AS gap_seconds
			FROM (
				(SELECT id FROM ads_runs WHERE session_saved_at=s.saved_at ORDER BY id DESC LIMIT 6)
				UNION
				(SELECT id FROM ads_runs WHERE session_saved_at=s.saved_at AND measurement_minutes IS NOT NULL
					ORDER BY id DESC LIMIT 5)
			) recent JOIN ads_runs r USING(id) JOIN http_attempts a ON a.ads_run_id=r.id
			JOIN http_responses h ON h.attempt_id=r.attempt_id
		) x) FROM ads_session s WHERE s.id=1`).
		Scan(&v.State, &v.AppID, &v.SavedAt, &v.CheckedAt, &v.ExpiredAt, &v.NextAt, &v.LastRunID, &v.LastError,
			&v.AgeSeconds, &v.Failures, &v.HTML503s, &v.MeasurementMinutes, &v.MeasurementStartedAt, &v.History)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	// A 042 worker can settle a success without knowing the new columns.
	if v.LastError == "" {
		v.Failures, v.HTML503s = 0, 0
	}
	if v.MeasurementStartedAt != nil && v.SavedAt != nil && v.MeasurementStartedAt.Before(*v.SavedAt) {
		v.MeasurementStartedAt, v.MeasurementMinutes = nil, 0
	}
	v.Health = v.State
	if v.State == "active" {
		switch {
		case v.HTML503s >= 2:
			v.Health = "suspected"
		case v.LastError != "" || v.Failures > 0:
			v.Health = "retry"
		}
	}
	return v, err
}

// MeasureSession changes only idle checks. It never brings forward a retry,
// a claimed slot, or a provider deadline.
func (s *Service) MeasureSession(ctx context.Context, enabled bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE ads_session SET
		measurement_started_at=CASE WHEN $1 AND (measurement_minutes=0 OR measurement_started_at<saved_at) THEN clock_timestamp() ELSE measurement_started_at END,
		measurement_minutes=CASE WHEN NOT $1 THEN 0 WHEN measurement_started_at<saved_at THEN 10 ELSE greatest(measurement_minutes,10) END
		WHERE id=1 AND (NOT $1 OR state='active')`, enabled)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNoSession
	}
	return err
}

// SaveSession replaces the stored session. The next background tick uses it,
// which also tells whether Apple accepts it.
func (s *Service) SaveSession(ctx context.Context, app int64, cookie string) error {
	if app <= 0 || apple.ValidateAdsCookie(cookie) != nil {
		return ErrBadSession
	}
	// Keep the header value only, without a pasted "Cookie:" name.
	sealed, err := s.seal(apple.MergeAdsCookie(cookie, nil))
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO ads_session(id,app_id,cookie,state) VALUES (1,$1,$2,'active')
		ON CONFLICT (id) DO UPDATE SET app_id=$1,cookie=$2,state='active',saved_at=clock_timestamp(),
		checked_at=NULL,expired_at=NULL,next_at=clock_timestamp(),probe_at=NULL,last_run_id=NULL,last_error='',
		failures=0,html_503s=0,health_run_id=NULL,
		measurement_started_at=CASE WHEN ads_session.measurement_minutes>0
			AND ads_session.measurement_started_at>=ads_session.saved_at THEN clock_timestamp() END,
		measurement_minutes=CASE WHEN ads_session.measurement_minutes>0
			AND ads_session.measurement_started_at>=ads_session.saved_at THEN 10 ELSE 0 END`, app, sealed)
	return err
}

func (s *Service) DeleteSession(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM ads_session WHERE id=1")
	return err
}

// capture keeps what one call returned for the session's own bookkeeping.
type capture struct {
	client  KeywordFetcher
	called  bool
	cookies []*http.Cookie
	refusal string
}

func (c *capture) AdsKeywordPopularity(ctx context.Context, cookie string, q apple.KeywordQuery) (apple.AdsResponse, error) {
	c.called = true
	r, err := c.client.AdsKeywordPopularity(ctx, cookie, q)
	c.cookies, c.refusal = r.Cookies, ""
	if r.Status == 400 || r.Status == 403 {
		c.refusal = apple.AdsKeywordRefusal(r.Body)
	}
	return r, err
}

// SessionBatch is one candidate request of the stored session.
type SessionBatch struct {
	Country string
	Terms   []string
	// Probe marks a single-keyword refresh during idle time.
	// Any successful keyword request starts the next idle interval.
	Probe bool
}

// savedAt identifies the saved session. heldUntil distinguishes this tick
// from a later claim that recovered the same session after a timeout.
type sessionClaim struct {
	savedAt, heldUntil time.Time
	successAt, started *time.Time
	probe              bool
	target             int
}

func (c sessionClaim) lock(ctx context.Context, tx pgx.Tx) error {
	var id int
	err := tx.QueryRow(ctx, `SELECT id FROM ads_session
		WHERE id=1 AND state='active' AND saved_at=$1 AND next_at=$2 AND next_at>clock_timestamp()
		AND (NOT $3 OR (measurement_started_at=$4 AND measurement_minutes>0))
		FOR SHARE`, c.savedAt, c.heldUntil, c.probe && c.started != nil, c.started).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errSessionChanged
	}
	return err
}

// SyncSession makes at most one request with the stored session: the first
// batch from next that is not already answered locally. It does nothing
// unless a session is active and due. The session ends when Apple rejects
// it, and no further request is made until a new one is saved.
func (s *Service) SyncSession(ctx context.Context, client KeywordFetcher,
	next func(context.Context, bool) ([]SessionBatch, error)) error {
	if len(s.sessionKey) == 0 {
		return nil
	}
	var app int64
	var sealed []byte
	var claim sessionClaim
	var probeAt *time.Time
	var target int
	var previousError string
	var now time.Time
	err := s.pool.QueryRow(ctx, `UPDATE ads_session SET next_at=clock_timestamp()+$1::interval,
			failures=CASE WHEN last_error='' OR health_run_id IS DISTINCT FROM last_run_id THEN 0 ELSE failures END,
			html_503s=CASE WHEN last_error='' OR health_run_id IS DISTINCT FROM last_run_id THEN 0 ELSE html_503s END,
			measurement_minutes=CASE WHEN measurement_started_at<saved_at THEN 0 ELSE measurement_minutes END,
			measurement_started_at=CASE WHEN measurement_started_at>=saved_at THEN measurement_started_at END
		WHERE id=1 AND state='active' AND next_at<=clock_timestamp()
		RETURNING app_id,cookie,saved_at,next_at,probe_at,
			checked_at,last_error,measurement_minutes,measurement_started_at,clock_timestamp()`,
		sessionHold.String()).Scan(&app, &sealed, &claim.savedAt, &claim.heldUntil, &probeAt,
		&claim.successAt, &previousError, &target, &claim.started, &now)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Anchor idle work to the last real success, including an ordinary
	// batch. This also supersedes the old six-hour probe deadline on 043.
	// Explicit measurements need their own quiet interval. Never let an
	// idle refresh interrupt them or a cached answer count as a success.
	if target == 0 {
		claim.started = nil
	}
	if claim.successAt != nil {
		idle := sessionIdle
		if target > 0 {
			idle = time.Duration(target) * time.Minute
		}
		due := claim.successAt.Add(idle)
		probeAt = &due
		// A retry can establish a baseline but never a timed sample.
		if target > 0 && previousError == "" && !now.Before(due) && now.Sub(due) < 2*time.Minute {
			claim.target = target
		}
	}
	probeDue := probeAt == nil || !now.Before(*probeAt)
	// Every outcome is written against the session that was claimed. A
	// session saved in the meantime keeps its own state.
	settle := func(set string, args ...any) error {
		args = append([]any{claim.savedAt, claim.heldUntil}, args...)
		// The outcome is written even while the service stops, within a bound.
		write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, err := s.pool.Exec(write, "UPDATE ads_session SET "+set+" WHERE id=1 AND state='active' AND saved_at=$1 AND next_at=$2", args...)
		return err
	}
	// Report requests have a different quota and must not delay the console.
	const resume = `(SELECT max(resume_at) FROM ads_runs WHERE resume_at IS NOT NULL AND query ? 'terms')`
	later := func(run *int64) error {
		// Keep scanning for new work. Wake on the first scheduler tick
		// after the idle deadline, even if the next local scan is later.
		var wake *time.Time
		if !probeDue {
			wake = probeAt
		}
		return settle(`next_at=greatest(least(clock_timestamp()+$3::interval,$5::timestamptz),`+resume+`),
			last_run_id=coalesce($4,last_run_id)`, sessionBusy.String(), run, wake)
	}
	html503 := false
	retry := func(code string, run *int64) error {
		return settle(`next_at=greatest(clock_timestamp()+$3::interval,`+resume+`),
			last_error=$4,last_run_id=coalesce($5,last_run_id),health_run_id=coalesce($5,health_run_id),
			failures=failures+CASE WHEN $5::bigint IS NULL THEN 0 ELSE 1 END,
			html_503s=CASE WHEN $5::bigint IS NULL THEN html_503s WHEN $6 THEN html_503s+1 ELSE 0 END,
			probe_at=CASE WHEN $7 AND $5::bigint IS NOT NULL THEN NULL ELSE probe_at END,
			measurement_minutes=CASE WHEN $8 AND measurement_started_at=$9 AND $5::bigint IS NOT NULL THEN 0 ELSE measurement_minutes END`,
			sessionRetry.String(), code, run, html503, claim.probe, claim.target > 0 && claim.probe, claim.started)
	}
	cookie, err := s.open(sealed)
	if err != nil {
		// The key changed. The stored value cannot be used again.
		return settle("state='expired',expired_at=clock_timestamp(),last_error='unreadable',measurement_minutes=0")
	}
	batches, err := next(ctx, probeDue)
	if err != nil {
		return errors.Join(err, retry("failed", nil))
	}
	seen := &capture{client: client}
	var t Ticket
	for _, b := range batches {
		if b.Probe && !probeDue {
			continue
		}
		claim.probe = b.Probe
		if !b.Probe {
			claim.target = 0
		}
		t, err = s.fetchKeywords(ctx, seen, cookie, apple.KeywordQuery{App: app, Country: b.Country, Terms: b.Terms}, &claim)
		if errors.Is(err, errSessionChanged) {
			// A user may have stopped a measurement without replacing
			// the session. Release only this claim, never a later one.
			return later(nil)
		}
		if errors.Is(err, archive.ErrDraining) {
			// Release our claim without recording a provider failure or
			// shortening an existing cooldown. Nothing was sent.
			return settle("next_at=greatest(clock_timestamp()," + resume + ")")
		}
		if err != nil {
			// Admission refused the call, for example during an Apple wait.
			return errors.Join(err, retry("busy", nil))
		}
		if seen.called {
			break
		}
		// This batch was answered within a day. Nothing was learned from it.
	}
	if !seen.called {
		return later(nil)
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		// The service is stopping. The answer says nothing about the session.
		return later(&t.RunID)
	}
	if err = s.Finish(ctx, t.RunID); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return later(&t.RunID)
		}
		return errors.Join(err, retry("failed", &t.RunID))
	}
	var state, message, contentType string
	var receivedAt time.Time
	var status, rows *int
	err = s.pool.QueryRow(ctx, `SELECT r.state,h.status,r.row_count,r.error_message,h.content_type,h.received_at FROM ads_runs r
		LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id WHERE r.id=$1`, t.RunID).Scan(&state, &status, &rows, &message, &contentType, &receivedAt)
	if err != nil {
		return errors.Join(err, retry("failed", &t.RunID))
	}
	code := 0
	if status != nil {
		code = *status
	}
	media, _, _ := strings.Cut(contentType, ";")
	html503 = code == 503 && strings.EqualFold(strings.TrimSpace(media), "text/html")
	switch {
	case code == 400 && seen.refusal == "unsupported_storefront":
		// Apple accepted the session and reported that this storefront is not
		// supported for keyword popularity. Mark the run so automatic sync
		// cools down this storefront without penalizing session health.
		write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_, _ = s.pool.Exec(write, `UPDATE ads_runs SET error_message='unsupported_storefront' WHERE id=$1 AND state='failed'`, t.RunID)
		cancel()
		return later(&t.RunID)
	case code == 403 && seen.refusal == "no_owned_app":
		// Apple accepted the session and refused the app. Asking again
		// changes nothing until the app id or the signed-in account does.
		return retry("no_owned_app", &t.RunID)
	case code == 401 || code == 403 || (code >= 300 && code < 400) || (state == "invalid" && message == apple.SignInPage):
		reason := "sign_in_page"
		if code != 200 {
			reason = fmt.Sprintf("http_%d", code)
		}
		return settle("state='expired',expired_at=clock_timestamp(),last_error=$3,last_run_id=$4,health_run_id=$4,failures=failures+1,html_503s=0,measurement_minutes=0", reason, t.RunID)
	case state == "done" && rows != nil && *rows > 0:
		sealed, err = s.seal(apple.MergeAdsCookie(cookie, seen.cookies))
		if err != nil {
			return errors.Join(err, retry("failed", &t.RunID))
		}
		return settle(`cookie=$3,checked_at=$6,failures=0,html_503s=0,health_run_id=NULL,
			measurement_minutes=CASE WHEN $8>0 AND measurement_minutes=$8 AND measurement_started_at=$9
				THEN CASE measurement_minutes WHEN 10 THEN 15 WHEN 15 THEN 20 WHEN 20 THEN 30 WHEN 30 THEN 60 ELSE 0 END
				ELSE measurement_minutes END,
			next_at=greatest(clock_timestamp()+$4::interval,`+resume+`),
			probe_at=$6::timestamptz+$7::interval,
			last_error='',last_run_id=$5`, sealed, sessionBusy.String(), t.RunID, receivedAt, sessionIdle.String(), claim.target, claim.started)
	case state == "done":
		return retry("no_answer", &t.RunID)
	case state == "invalid":
		return retry("invalid", &t.RunID)
	case code > 0:
		return retry(fmt.Sprintf("http_%d", code), &t.RunID)
	default:
		// No answer arrived. That says nothing about the session.
		return retry("network", &t.RunID)
	}
}
