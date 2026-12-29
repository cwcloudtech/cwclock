package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"cwclock-api/internal/models"
	"cwclock-api/internal/utils"
)

type ApiKeyStore struct {
	pool *pgxpool.Pool
}

func NewApiKeyStore(pool *pgxpool.Pool) *ApiKeyStore {
	return &ApiKeyStore{pool: pool}
}

// generateToken returns a random 32-byte, hex-encoded plaintext API key.
func generateToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return utils.EMPTY, err
	}
	return hex.EncodeToString(buf), nil
}

func scanApiKey(row pgx.Row) (models.ApiKey, error) {
	var k models.ApiKey
	if err := row.Scan(&k.ID, &k.UserID, &k.Description, &k.ExpiresAt, &k.CreatedAt, &k.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ApiKey{}, ErrNotFound
		}
		return models.ApiKey{}, err
	}
	return k, nil
}

// Create mints a new API key for userID and returns both the stored record
// and the plaintext token - the only time the plaintext is ever available.
func (s *ApiKeyStore) Create(ctx context.Context, userID, description string, expiresAt *time.Time) (models.ApiKey, string, error) {
	token, err := generateToken()
	if err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}

	row := s.pool.QueryRow(ctx, `
		INSERT INTO api_keys (user_id, key_hash, description, expires_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id, user_id, description, expires_at, created_at, updated_at
	`, userID, utils.HashToken(token), description, expiresAt)
	k, err := scanApiKey(row)
	if err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	return k, token, nil
}

// RenewPromptKey creates the key of a new external prompt, valid for ttl. The
// key of the user's previous prompt expires at once, and the older expired ones
// are deleted. The user is locked so that concurrent renewals leave a single
// live key.
func (s *ApiKeyStore) RenewPromptKey(ctx context.Context, userID string, ttl time.Duration) (models.ApiKey, string, error) {
	token, err := generateToken()
	if err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	var k models.ApiKey
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var locked string
		if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID).Scan(&locked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM api_keys WHERE user_id = $1 AND description = $2 AND expires_at <= now()
		`, userID, models.PromptKeyName); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE api_keys SET expires_at = now(), updated_at = now() WHERE user_id = $1 AND description = $2
		`, userID, models.PromptKeyName); err != nil {
			return err
		}
		k, err = scanApiKey(tx.QueryRow(ctx, `
			INSERT INTO api_keys (user_id, key_hash, description, expires_at)
			VALUES ($1, $2, $3, $4)
			RETURNING id, user_id, description, expires_at, created_at, updated_at
		`, userID, utils.HashToken(token), models.PromptKeyName, time.Now().Add(ttl)))
		return err
	})
	if err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	return k, token, nil
}

// CreateWebCLIKey mints a short-lived API key for a Web CLI terminal, valid for
// ttl, and returns it with its plaintext token. Each terminal gets its own key
// (a random suffix on the reserved WebCLIKeyPrefix) so several open terminals
// never clobber one another; the modal revokes it on close. The user's own
// web-cli-* keys that have already expired are purged first, cleaning up any a
// failed close-time revocation left behind.
func (s *ApiKeyStore) CreateWebCLIKey(ctx context.Context, userID string, ttl time.Duration) (models.ApiKey, string, error) {
	suffix, err := generateToken()
	if err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	if _, err := s.PurgeExpiredByPrefix(ctx, userID, models.WebCLIKeyPrefix); err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	// suffix is 64 hex chars; the first 12 keep the description short while
	// staying unique enough to tell concurrent terminals apart in the list.
	return s.Create(ctx, userID, models.WebCLIKeyPrefix+suffix[:12], ptrTime(time.Now().Add(ttl)))
}

func ptrTime(t time.Time) *time.Time { return &t }

// ListByUser returns userID's API keys, most recently created first. The AI
// assistant's own short-lived ai-agent-* tool keys are listed too, so the user
// sees them and can revoke one through the normal Delete.
func (s *ApiKeyStore) ListByUser(ctx context.Context, userID string) ([]models.ApiKey, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, description, expires_at, created_at, updated_at
		FROM api_keys WHERE user_id = $1
		ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	keys := []models.ApiKey{}
	for rows.Next() {
		k, err := scanApiKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// PurgeExpiredByPrefix deletes userID's keys whose description starts with
// prefix and whose expiration has passed (timestamp precision). It is how the
// AI assistant cleans up the ai-agent-* tool keys a failed deletion left behind:
// the prefix is reserved for those (users can't create one), and a key without
// an expiration is never touched. Returns how many keys were removed.
func (s *ApiKeyStore) PurgeExpiredByPrefix(ctx context.Context, userID, prefix string) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM api_keys
		WHERE user_id = $1
		  AND lower(left(description, length($2))) = lower($2)
		  AND expires_at IS NOT NULL AND expires_at <= now()
	`, userID, prefix)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Delete revokes an API key, scoped to its owner so a user can never revoke
// someone else's key.
func (s *ApiKeyStore) Delete(ctx context.Context, userID, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM api_keys WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// VerifyHash looks up the user a still-valid (non-expired) API key belongs
// to, by the sha256 hash of its plaintext token.
func (s *ApiKeyStore) VerifyHash(ctx context.Context, hash string) (string, error) {
	var userID string
	err := s.pool.QueryRow(ctx, `
		SELECT user_id FROM api_keys
		WHERE key_hash = $1 AND (expires_at IS NULL OR expires_at > now())
	`, hash).Scan(&userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return utils.EMPTY, ErrNotFound
		}
		return utils.EMPTY, err
	}
	return userID, nil
}
