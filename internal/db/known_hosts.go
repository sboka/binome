package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"binome/internal/model"
	"golang.org/x/crypto/bcrypt"
)

const (
	settingAuthUser     = "auth_user"
	settingAuthPassHash = "auth_pass_hash"
	defaultAdminUser    = "admin"
	bootstrapPassBytes  = 15 // 20 base64url chars, 120 bits of entropy
)

// BootstrapOrLoadAuth resolves the admin username and ensures a bcrypt password hash is
// available in the settings table when authentication is managed by the database (i.e.
// AUTH_PASSWORD is not set in the environment and AUTH_DISABLED is false).
//
// On the very first startup with an empty database, it generates a random password and
// returns it in generatedPass so main can print it once in the logs; on subsequent starts
// generatedPass is empty.
func (s *Store) BootstrapOrLoadAuth(envUser string) (username, generatedPass string, err error) {
	username = strings.TrimSpace(envUser)
	if username == "" {
		if u, _ := s.GetSetting(settingAuthUser); u != "" {
			username = u
		} else {
			username = defaultAdminUser
		}
	}
	_ = s.SetSetting(settingAuthUser, username)

	existing, err := s.GetSetting(settingAuthPassHash)
	if err != nil {
		return "", "", err
	}
	if existing != "" {
		return username, "", nil
	}

	buf := make([]byte, bootstrapPassBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("failed to generate bootstrap password: %w", err)
	}
	generatedPass = "mbw_" + base64.RawURLEncoding.EncodeToString(buf)
	if err := s.SetAdminPassword(username, generatedPass); err != nil {
		return "", "", err
	}
	return username, generatedPass, nil
}

// SetAdminPassword updates the stored admin username and bcrypt password hash.
func (s *Store) SetAdminPassword(username, newPassword string) error {
	if len(newPassword) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	if username = strings.TrimSpace(username); username == "" {
		username = defaultAdminUser
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}
	if err := s.SetSetting(settingAuthUser, username); err != nil {
		return err
	}
	return s.SetSetting(settingAuthPassHash, string(hash))
}

// VerifyAdminCredentials checks u and p against the stored admin user and bcrypt hash.
func (s *Store) VerifyAdminCredentials(u, p string) bool {
	if u == "" || p == "" {
		return false
	}
	storedUser, err := s.GetSetting(settingAuthUser)
	if err != nil || storedUser == "" {
		storedUser = defaultAdminUser
	}
	if u != storedUser {
		return false
	}
	hash, err := s.GetSetting(settingAuthPassHash)
	if err != nil || hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil
}

// ---------------------- Known SSH Hosts (TOFU) ----------------------

func normalizeHost(h string) string {
	return strings.ToLower(strings.TrimSpace(h))
}

// GetKnownHost looks up a trusted host key for (host, port, keyType). Returns (nil, nil) if none.
func (s *Store) GetKnownHost(host string, port int, keyType string) (*model.KnownHost, error) {
	if port <= 0 {
		port = 22
	}
	row := s.db.QueryRow(`
		SELECT id, host, port, key_type, public_key, fingerprint, first_seen, last_seen
		FROM known_hosts
		WHERE host = ? AND port = ? AND key_type = ?
	`, normalizeHost(host), port, keyType)
	var kh model.KnownHost
	var first, last string
	if err := row.Scan(&kh.ID, &kh.Host, &kh.Port, &kh.KeyType, &kh.PublicKey, &kh.Fingerprint, &first, &last); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	kh.FirstSeen, _ = time.Parse(time.RFC3339, first)
	kh.LastSeen, _ = time.Parse(time.RFC3339, last)
	return &kh, nil
}

// GetKnownHostsForEndpoint returns all trusted keys recorded for (host, port).
func (s *Store) GetKnownHostsForEndpoint(host string, port int) ([]model.KnownHost, error) {
	if port <= 0 {
		port = 22
	}
	rows, err := s.db.Query(`
		SELECT id, host, port, key_type, public_key, fingerprint, first_seen, last_seen
		FROM known_hosts
		WHERE host = ? AND port = ?
		ORDER BY key_type ASC
	`, normalizeHost(host), port)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.KnownHost, 0)
	for rows.Next() {
		var kh model.KnownHost
		var first, last string
		if err := rows.Scan(&kh.ID, &kh.Host, &kh.Port, &kh.KeyType, &kh.PublicKey, &kh.Fingerprint, &first, &last); err != nil {
			return nil, err
		}
		kh.FirstSeen, _ = time.Parse(time.RFC3339, first)
		kh.LastSeen, _ = time.Parse(time.RFC3339, last)
		out = append(out, kh)
	}
	return out, rows.Err()
}

// ListKnownHosts returns all trusted host keys ordered by host and port.
func (s *Store) ListKnownHosts() ([]model.KnownHost, error) {
	rows, err := s.db.Query(`
		SELECT id, host, port, key_type, public_key, fingerprint, first_seen, last_seen
		FROM known_hosts
		ORDER BY host ASC, port ASC, key_type ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.KnownHost, 0)
	for rows.Next() {
		var kh model.KnownHost
		var first, last string
		if err := rows.Scan(&kh.ID, &kh.Host, &kh.Port, &kh.KeyType, &kh.PublicKey, &kh.Fingerprint, &first, &last); err != nil {
			return nil, err
		}
		kh.FirstSeen, _ = time.Parse(time.RFC3339, first)
		kh.LastSeen, _ = time.Parse(time.RFC3339, last)
		out = append(out, kh)
	}
	return out, rows.Err()
}

// SaveKnownHost records or updates a trusted host key.
func (s *Store) SaveKnownHost(host string, port int, keyType, publicKey, fingerprint string) error {
	if port <= 0 {
		port = 22
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.Exec(`
		INSERT INTO known_hosts (host, port, key_type, public_key, fingerprint, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(host, port, key_type) DO UPDATE SET
			public_key = excluded.public_key,
			fingerprint = excluded.fingerprint,
			last_seen = excluded.last_seen
	`, normalizeHost(host), port, keyType, publicKey, fingerprint, now, now)
	return err
}

// TouchKnownHost updates last_seen for an existing trusted host key.
func (s *Store) TouchKnownHost(id int64) {
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = s.db.Exec("UPDATE known_hosts SET last_seen = ? WHERE id = ?", now, id)
}

// DeleteKnownHost removes a single known_hosts row by ID.
func (s *Store) DeleteKnownHost(id int64) error {
	_, err := s.db.Exec("DELETE FROM known_hosts WHERE id = ?", id)
	return err
}

// DeleteKnownHostsByEndpoint forgets all keys for a host (and optional port; 0 = any port).
func (s *Store) DeleteKnownHostsByEndpoint(host string, port int) (int64, error) {
	host = normalizeHost(host)
	var (
		res interface{ RowsAffected() (int64, error) }
		err error
	)
	if port > 0 {
		res, err = s.db.Exec("DELETE FROM known_hosts WHERE host = ? AND port = ?", host, port)
	} else {
		res, err = s.db.Exec("DELETE FROM known_hosts WHERE host = ?", host)
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
