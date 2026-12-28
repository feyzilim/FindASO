package search

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"regexp"
	"strings"

	"findaso/internal/openrouter"
	"github.com/jackc/pgx/v5"
)

var ErrAISettings = errors.New("invalid or missing OpenRouter settings")
var ErrAIMetadata = errors.New("no localized app metadata")
var keyFormat = regexp.MustCompile(`^sk-or-[a-zA-Z0-9_-]{12,500}$`)

type AISettings struct {
	Storage    bool   `json:"storage"`
	Configured bool   `json:"configured"`
	Model      string `json:"model"`
	Revision   int64  `json:"revision,omitempty"`
}

// Keep the encryption key outside database backups and separate from Apple Ads.
func (s *Service) SetAIKey(secret []byte) {
	if len(secret) < 32 {
		return
	}
	key := sha256.Sum256(append([]byte("openaso openrouter v1\n"), secret...))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return
	}
	s.aiCipher, _ = cipher.NewGCMWithRandomNonce(block)
}

func (s *Service) AISettings(ctx context.Context) (AISettings, error) {
	v := AISettings{Storage: s.aiCipher != nil}
	err := s.pool.QueryRow(ctx, "SELECT model,(extract(epoch FROM updated_at)*1000000)::bigint FROM openrouter_settings WHERE id=1").Scan(&v.Model, &v.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	v.Configured = v.Storage && err == nil
	return v, err
}
func (s *Service) SaveAI(ctx context.Context, model, key string) error {
	key = strings.TrimSpace(key)
	if s.aiCipher == nil || !openrouter.ValidModel(model) || (key != "" && !keyFormat.MatchString(key)) {
		return ErrAISettings
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var sealed []byte
		if key != "" {
			sealed = s.aiCipher.Seal(nil, nil, []byte(key), []byte("openrouter_settings"))
			tag, err := tx.Exec(ctx, `INSERT INTO openrouter_settings(id,model,api_key) VALUES(1,$1,$2)
				ON CONFLICT(id) DO NOTHING`, model, sealed)
			if err != nil || tag.RowsAffected() == 1 {
				return err
			}
		}
		var previous string
		var encrypted []byte
		err := tx.QueryRow(ctx, "SELECT model,api_key FROM openrouter_settings WHERE id=1 FOR UPDATE").Scan(&previous, &encrypted)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAISettings
		}
		if err != nil {
			return err
		}
		// updated_at is also the authorization checked by queued jobs.
		// Random nonces make identical plaintexts compare unequal on disk.
		if key != "" {
			current, err := s.aiCipher.Open(nil, nil, encrypted, []byte("openrouter_settings"))
			if err == nil && subtle.ConstantTimeCompare(current, []byte(key)) == 1 {
				sealed = nil
			}
		}
		if sealed == nil && model == previous {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE openrouter_settings SET model=$1,api_key=coalesce($2,api_key),
			updated_at=clock_timestamp() WHERE id=1`, model, sealed)
		if err != nil {
			return err
		}
		return updateAIPlans(ctx, tx, false)
	})
}
func (s *Service) DeleteAI(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM openrouter_settings WHERE id=1"); err != nil {
			return err
		}
		return updateAIPlans(ctx, tx, true)
	})
}

// Mark only the current, unfrozen round. A deletion also withdraws future
// consent. Keep a completed daily round's outcome until its next Lookup.
func updateAIPlans(ctx context.Context, tx pgx.Tx, removed bool) error {
	// An MCP approval covers one exact model and settings revision.
	if _, err := tx.Exec(ctx, `UPDATE app_discovery_plans SET mode='off',next_at=NULL,lookup_run_id=NULL,use_ai=false,ai_notice='settings_changed'
 WHERE approved_model IS NOT NULL AND mode<>'off'`); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE app_discovery_plans SET use_ai=NOT $1,
		progress_reason=CASE WHEN progress_reason='ai_pending' THEN 'ai_settings_changed' ELSE progress_reason END,
		ai_notice=CASE WHEN progress_reason IN ('scheduled','lookup_pending','lookup_deferred','ai_pending')
			THEN 'settings_changed' ELSE ai_notice END
		WHERE use_ai AND ($1 OR (mode<>'off' AND candidate_count=0))`, removed)
	return err
}

func (s *Service) AIModels(ctx context.Context) ([]openrouter.Model, error) {
	return s.aiClient.Models(ctx)
}
