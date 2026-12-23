package db

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"binome/internal/model"
	"github.com/google/uuid"
)

// ErrTokenNotFound is returned when a requested token cannot be found.
var ErrTokenNotFound = errors.New("token not found")

// ErrTokenRevoked is returned when a token has been revoked.
var ErrTokenRevoked = errors.New("token has been revoked")

// ErrTokenExpired is returned when a token has expired.
var ErrTokenExpired = errors.New("token has expired")

// HashToken calculates the SHA-256 hash of a raw token string for secure database lookup.
func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// generateSecureToken creates a new random token string with prefix "mbw_tok_".
func generateSecureToken() (string, string, string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", "", "", fmt.Errorf("failed to generate random token: %w", err)
	}
	rawToken := "mbw_tok_" + hex.EncodeToString(b)
	tokenHash := HashToken(rawToken)
	tokenPrefix := rawToken[:16] + "..." // E.g., "mbw_tok_1a2b3c4d..."
	return rawToken, tokenHash, tokenPrefix, nil
}

// CreateToken generates a new secure API token, hashes it, and stores the record in SQLite.
// The raw token is returned alongside the model and is never stored unhashed.
func (s *Store) CreateToken(name string, permissions []string, expiresAt *time.Time) (*model.APIToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "API Token"
	}

	if permissions == nil {
		permissions = []string{}
	}

	rawToken, tokenHash, tokenPrefix, err := generateSecureToken()
	if err != nil {
		return nil, "", err
	}

	permsJSON, err := json.Marshal(permissions)
	if err != nil {
		return nil, "", fmt.Errorf("failed to encode permissions: %w", err)
	}

	id := uuid.New().String()
	now := time.Now().UTC()

	var expiresVal any
	if expiresAt != nil {
		expiresVal = expiresAt.UTC()
	}

	query := `
		INSERT INTO api_tokens (id, name, token_hash, token_prefix, permissions, created_at, expires_at, revoked)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0)
	`
	_, err = s.db.Exec(query, id, name, tokenHash, tokenPrefix, string(permsJSON), now, expiresVal)
	if err != nil {
		return nil, "", fmt.Errorf("failed to insert token: %w", err)
	}

	tok := &model.APIToken{
		ID:          id,
		Name:        name,
		TokenPrefix: tokenPrefix,
		Permissions: permissions,
		CreatedAt:   now,
		ExpiresAt:   expiresAt,
		Revoked:     false,
	}

	return tok, rawToken, nil
}

// ListTokens returns all stored API tokens sorted by creation date descending.
func (s *Store) ListTokens() ([]model.APIToken, error) {
	query := `
		SELECT id, name, token_prefix, permissions, created_at, expires_at, last_used_at, revoked
		FROM api_tokens
		ORDER BY created_at DESC
	`
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("failed to query tokens: %w", err)
	}
	defer rows.Close()

	var tokens []model.APIToken
	for rows.Next() {
		var tok model.APIToken
		var permsJSON string
		var expiresAt, lastUsedAt sql.NullTime
		var revokedInt int

		if err := rows.Scan(
			&tok.ID,
			&tok.Name,
			&tok.TokenPrefix,
			&permsJSON,
			&tok.CreatedAt,
			&expiresAt,
			&lastUsedAt,
			&revokedInt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan token: %w", err)
		}

		tok.Revoked = revokedInt == 1
		if expiresAt.Valid {
			t := expiresAt.Time.UTC()
			tok.ExpiresAt = &t
		}
		if lastUsedAt.Valid {
			t := lastUsedAt.Time.UTC()
			tok.LastUsedAt = &t
		}

		if err := json.Unmarshal([]byte(permsJSON), &tok.Permissions); err != nil {
			tok.Permissions = []string{}
		}

		tokens = append(tokens, tok)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if tokens == nil {
		tokens = []model.APIToken{}
	}

	return tokens, nil
}

// ValidateToken verifies a raw token string by hash, checking revocation and expiration.
// If valid, it asynchronously records the last_used_at timestamp.
func (s *Store) ValidateToken(rawToken string) (*model.APIToken, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, ErrTokenNotFound
	}

	tokenHash := HashToken(rawToken)
	query := `
		SELECT id, name, token_prefix, permissions, created_at, expires_at, last_used_at, revoked
		FROM api_tokens
		WHERE token_hash = ?
	`

	var tok model.APIToken
	var permsJSON string
	var expiresAt, lastUsedAt sql.NullTime
	var revokedInt int

	err := s.db.QueryRow(query, tokenHash).Scan(
		&tok.ID,
		&tok.Name,
		&tok.TokenPrefix,
		&permsJSON,
		&tok.CreatedAt,
		&expiresAt,
		&lastUsedAt,
		&revokedInt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTokenNotFound
		}
		return nil, fmt.Errorf("failed to fetch token: %w", err)
	}

	tok.Revoked = revokedInt == 1
	if expiresAt.Valid {
		t := expiresAt.Time.UTC()
		tok.ExpiresAt = &t
	}
	if lastUsedAt.Valid {
		t := lastUsedAt.Time.UTC()
		tok.LastUsedAt = &t
	}

	if err := json.Unmarshal([]byte(permsJSON), &tok.Permissions); err != nil {
		tok.Permissions = []string{}
	}

	if tok.Revoked {
		return nil, ErrTokenRevoked
	}

	if tok.ExpiresAt != nil && time.Now().UTC().After(*tok.ExpiresAt) {
		return nil, ErrTokenExpired
	}

	// Record last used asynchronously
	now := time.Now().UTC()
	tok.LastUsedAt = &now
	go func(id string, t time.Time) {
		_, _ = s.db.Exec("UPDATE api_tokens SET last_used_at = ? WHERE id = ?", t, id)
	}(tok.ID, now)

	return &tok, nil
}

// RotateToken generates a new secret for an existing token ID, invalidating previous hashes.
func (s *Store) RotateToken(id string) (*model.APIToken, string, error) {
	rawToken, tokenHash, tokenPrefix, err := generateSecureToken()
	if err != nil {
		return nil, "", err
	}

	query := `
		UPDATE api_tokens
		SET token_hash = ?, token_prefix = ?, revoked = 0
		WHERE id = ?
	`
	res, err := s.db.Exec(query, tokenHash, tokenPrefix, id)
	if err != nil {
		return nil, "", fmt.Errorf("failed to rotate token: %w", err)
	}

	rows, err := res.RowsAffected()
	if err != nil || rows == 0 {
		return nil, "", ErrTokenNotFound
	}

	// Fetch updated record
	tokens, err := s.ListTokens()
	if err != nil {
		return nil, "", err
	}
	for _, t := range tokens {
		if t.ID == id {
			return &t, rawToken, nil
		}
	}

	return nil, "", ErrTokenNotFound
}

// RevokeToken marks an active token as revoked.
func (s *Store) RevokeToken(id string) error {
	res, err := s.db.Exec("UPDATE api_tokens SET revoked = 1 WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("failed to revoke token: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil || rows == 0 {
		return ErrTokenNotFound
	}
	return nil
}

// DeleteToken permanently deletes a token record from SQLite.
func (s *Store) DeleteToken(id string) error {
	res, err := s.db.Exec("DELETE FROM api_tokens WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("failed to delete token: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil || rows == 0 {
		return ErrTokenNotFound
	}
	return nil
}
