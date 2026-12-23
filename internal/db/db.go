package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"binome/internal/logging"
	"binome/internal/model"
	"binome/internal/secrets"
	_ "modernc.org/sqlite"
)

// Store is the SQLite-backed persistence layer. All credential fields (session passwords,
// private keys and passphrases) are transparently encrypted with AES-256-GCM before they
// reach disk and decrypted on read; there is no code path that writes them in plaintext.
type Store struct {
	db     *sql.DB
	cipher *secrets.Cipher
}

const cryptoCanaryKey = "crypto_canary"
const cryptoCanaryValue = "binome-crypto-canary-v1"

// New initializes an embedded SQLite database at the given path. The encryption key is
// resolved via secrets.LoadOrCreate (env override or <db dir>/secret.key).
func New(dbPath string) (*Store, error) {
	c, err := secrets.LoadOrCreate(filepath.Dir(dbPath))
	if err != nil {
		return nil, fmt.Errorf("failed to load encryption key: %w", err)
	}
	return NewWithCipher(dbPath, c)
}

// NewWithCipher initializes the database with an explicit encryption cipher.
func NewWithCipher(dbPath string, c *secrets.Cipher) (*Store, error) {
	if c == nil {
		return nil, errors.New("an encryption cipher is required")
	}
	dir := filepath.Dir(dbPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("failed to create db directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	// Optimize SQLite for embedded concurrent read/writes
	if _, err := db.Exec(`
		PRAGMA journal_mode = WAL;
		PRAGMA busy_timeout = 5000;
		PRAGMA foreign_keys = ON;
	`); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to configure pragmas: %w", err)
	}

	// Restrict database file permissions to the service user (best effort; no-op on Windows).
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Chmod(dbPath+suffix, 0o600)
	}

	s := &Store{db: db, cipher: c}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}
	if err := s.verifyOrInitCanary(); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.migrateEncryptSecrets(); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to encrypt legacy plaintext secrets: %w", err)
	}

	return s, nil
}

// CipherInfo returns the key source and fingerprint for startup diagnostics.
func (s *Store) CipherInfo() (source, keyID string) {
	return s.cipher.Source(), s.cipher.KeyID()
}

// verifyOrInitCanary detects a wrong/rotated key at startup instead of failing later on
// individual sessions.
func (s *Store) verifyOrInitCanary() error {
	var stored string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", cryptoCanaryKey).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		enc, err := s.cipher.Encrypt(cryptoCanaryValue)
		if err != nil {
			return err
		}
		_, err = s.db.Exec("INSERT INTO settings (key, value) VALUES (?, ?)", cryptoCanaryKey, enc)
		return err
	}
	if err != nil {
		return err
	}
	plain, err := s.cipher.Decrypt(stored)
	if err != nil || plain != cryptoCanaryValue {
		return fmt.Errorf("encryption key mismatch: the database was encrypted with a different key than %s (key id %s). "+
			"Restore the original secret.key / %s, or start with a fresh database", s.cipher.Source(), s.cipher.KeyID(), secrets.EnvKey)
	}
	return nil
}

// migrateEncryptSecrets encrypts any credential stored in plaintext by older versions.
func (s *Store) migrateEncryptSecrets() error {
	rows, err := s.db.Query(`
		SELECT id, password, key_content, passphrase FROM sessions
		WHERE (password != '' AND password NOT LIKE 'enc:v1:%')
		   OR (key_content != '' AND key_content NOT LIKE 'enc:v1:%')
		   OR (passphrase != '' AND passphrase NOT LIKE 'enc:v1:%')
	`)
	if err != nil {
		return err
	}
	type row struct{ id, pw, key, pp string }
	var pending []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.pw, &r.key, &r.pp); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, r)
	}
	rows.Close()
	if len(pending) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range pending {
		pw, err := s.cipher.Encrypt(r.pw)
		if err != nil {
			return err
		}
		key, err := s.cipher.Encrypt(r.key)
		if err != nil {
			return err
		}
		pp, err := s.cipher.Encrypt(r.pp)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE sessions SET password = ?, key_content = ?, passphrase = ? WHERE id = ?", pw, key, pp, r.id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	logging.Warnf("Security: encrypted credentials of %d legacy session(s) at rest", len(pending))
	return nil
}

// encryptSecrets returns the encrypted forms of a session's credential fields.
func (s *Store) encryptSecrets(sess *model.Session) (pw, key, pp string, err error) {
	if pw, err = s.cipher.Encrypt(sess.Password); err != nil {
		return
	}
	if key, err = s.cipher.Encrypt(sess.KeyContent); err != nil {
		return
	}
	pp, err = s.cipher.Encrypt(sess.Passphrase)
	return
}

// decryptSecrets decrypts a session's credential fields in place.
func (s *Store) decryptSecrets(sess *model.Session) error {
	var err error
	if sess.Password, err = s.cipher.Decrypt(sess.Password); err != nil {
		return fmt.Errorf("session %s: %w", sess.ID, err)
	}
	if sess.KeyContent, err = s.cipher.Decrypt(sess.KeyContent); err != nil {
		return fmt.Errorf("session %s: %w", sess.ID, err)
	}
	if sess.Passphrase, err = s.cipher.Decrypt(sess.Passphrase); err != nil {
		return fmt.Errorf("session %s: %w", sess.ID, err)
	}
	return nil
}

// addColumnIfMissing performs an idempotent ALTER TABLE ADD COLUMN.
func (s *Store) addColumnIfMissing(table, column, definition string) error {
	rows, err := s.db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	rows.Close()
	_, err = s.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	return err
}

// sessionColumns is the canonical SELECT column list matching scanSession.
const sessionColumns = `id, name, folder, protocol, host, port, username, auth_type,
		       password, key_path, key_content, passphrase, proxy_jump,
		       initial_command, terminal_font, terminal_theme, tags, strict_host_key_checking,
		       created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

// scanSession scans a row selected with sessionColumns and decrypts its credentials.
func (s *Store) scanSession(row rowScanner) (*model.Session, error) {
	var sess model.Session
	var tagsJSON, createdAt, updatedAt string
	if err := row.Scan(
		&sess.ID, &sess.Name, &sess.Folder, &sess.Protocol, &sess.Host, &sess.Port,
		&sess.Username, &sess.AuthType, &sess.Password, &sess.KeyPath, &sess.KeyContent,
		&sess.Passphrase, &sess.ProxyJump, &sess.InitialCommand, &sess.TerminalFont,
		&sess.TerminalTheme, &tagsJSON, &sess.StrictHostKeyChecking, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(tagsJSON), &sess.Tags)
	sess.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	sess.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	if err := s.decryptSecrets(&sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS sessions (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		folder TEXT NOT NULL DEFAULT '',
		protocol TEXT NOT NULL DEFAULT 'ssh',
		host TEXT NOT NULL,
		port INTEGER NOT NULL DEFAULT 22,
		username TEXT NOT NULL DEFAULT '',
		auth_type TEXT NOT NULL DEFAULT 'password',
		password TEXT NOT NULL DEFAULT '',
		key_path TEXT NOT NULL DEFAULT '',
		key_content TEXT NOT NULL DEFAULT '',
		passphrase TEXT NOT NULL DEFAULT '',
		proxy_jump TEXT NOT NULL DEFAULT '',
		initial_command TEXT NOT NULL DEFAULT '',
		terminal_font TEXT NOT NULL DEFAULT '',
		terminal_theme TEXT NOT NULL DEFAULT '',
		tags TEXT NOT NULL DEFAULT '[]',
		strict_host_key_checking TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL,
		updated_at DATETIME NOT NULL
	);

	CREATE INDEX IF NOT EXISTS idx_sessions_folder ON sessions(folder);
	CREATE INDEX IF NOT EXISTS idx_sessions_name ON sessions(name);

	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS mcp_audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp DATETIME NOT NULL,
		transport TEXT NOT NULL DEFAULT 'stdio',
		tool_name TEXT NOT NULL,
		target_host TEXT NOT NULL DEFAULT '',
		session_id TEXT NOT NULL DEFAULT '',
		summary TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'ok',
		duration_ms INTEGER NOT NULL DEFAULT 0,
		actor TEXT NOT NULL DEFAULT '',
		client_ip TEXT NOT NULL DEFAULT '',
		error_message TEXT NOT NULL DEFAULT '',
		exit_code INTEGER NOT NULL DEFAULT -1,
		bytes INTEGER NOT NULL DEFAULT -1
	);

	CREATE INDEX IF NOT EXISTS idx_mcp_audit_timestamp ON mcp_audit_logs(timestamp DESC);

	CREATE TABLE IF NOT EXISTS api_tokens (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		token_hash TEXT NOT NULL UNIQUE,
		token_prefix TEXT NOT NULL,
		permissions TEXT NOT NULL DEFAULT '[]',
		created_at DATETIME NOT NULL,
		expires_at DATETIME,
		last_used_at DATETIME,
		revoked INTEGER NOT NULL DEFAULT 0
	);

	CREATE INDEX IF NOT EXISTS idx_api_tokens_hash ON api_tokens(token_hash);

	CREATE TABLE IF NOT EXISTS known_hosts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		host TEXT NOT NULL,
		port INTEGER NOT NULL DEFAULT 22,
		key_type TEXT NOT NULL,
		public_key TEXT NOT NULL,
		fingerprint TEXT NOT NULL,
		first_seen DATETIME NOT NULL,
		last_seen DATETIME NOT NULL,
		UNIQUE(host, port, key_type)
	);

	CREATE INDEX IF NOT EXISTS idx_known_hosts_endpoint ON known_hosts(host, port);
	`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}

	// Idempotent column migrations for existing databases.
	if err := s.addColumnIfMissing("sessions", "strict_host_key_checking", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("mcp_audit_logs", "actor", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("mcp_audit_logs", "client_ip", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("mcp_audit_logs", "error_message", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("mcp_audit_logs", "exit_code", "INTEGER NOT NULL DEFAULT -1"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("mcp_audit_logs", "bytes", "INTEGER NOT NULL DEFAULT -1"); err != nil {
		return err
	}

	return s.migrateDeduplicateSessions()
}

// migrateDeduplicateSessions scans legacy databases created prior to deterministic UUIDs,
// consolidates duplicate sessions pointing to the same endpoint, and migrates IDs to deterministic UUIDs.
func (s *Store) migrateDeduplicateSessions() error {
	var migrated string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = 'migration_dedup_v1'").Scan(&migrated)
	if err == nil && migrated == "true" {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`
		SELECT id, name, folder, protocol, host, port, username, auth_type,
		       password, key_path, key_content, passphrase, proxy_jump,
		       initial_command, terminal_font, terminal_theme, tags, created_at, updated_at
		FROM sessions
		ORDER BY created_at ASC
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	type rawSession struct {
		sess    model.Session
		tags    string
		created string
		updated string
	}

	var all []rawSession
	for rows.Next() {
		var r rawSession
		if err := rows.Scan(
			&r.sess.ID, &r.sess.Name, &r.sess.Folder, &r.sess.Protocol, &r.sess.Host, &r.sess.Port,
			&r.sess.Username, &r.sess.AuthType, &r.sess.Password, &r.sess.KeyPath, &r.sess.KeyContent,
			&r.sess.Passphrase, &r.sess.ProxyJump, &r.sess.InitialCommand, &r.sess.TerminalFont,
			&r.sess.TerminalTheme, &r.tags, &r.created, &r.updated,
		); err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(r.tags), &r.sess.Tags)
		r.sess.CreatedAt, _ = time.Parse(time.RFC3339, r.created)
		r.sess.UpdatedAt, _ = time.Parse(time.RFC3339, r.updated)
		all = append(all, r)
	}
	_ = rows.Close()

	if len(all) == 0 {
		_, _ = tx.Exec("INSERT INTO settings (key, value) VALUES ('migration_dedup_v1', 'true') ON CONFLICT(key) DO UPDATE SET value = 'true'")
		return tx.Commit()
	}

	groups := make(map[string][]rawSession)
	for _, item := range all {
		detID := item.sess.DeterministicID()
		groups[detID] = append(groups[detID], item)
	}

	for detID, items := range groups {
		if len(items) == 1 && items[0].sess.ID == detID {
			continue
		}

		var oldIDs []string
		for _, it := range items {
			oldIDs = append(oldIDs, it.sess.ID)
		}

		merged := items[0].sess
		merged.ID = detID

		for i := 1; i < len(items); i++ {
			other := items[i].sess
			if merged.Name == "" || merged.Name == merged.Host {
				if other.Name != "" && other.Name != other.Host {
					merged.Name = other.Name
				}
			}
			if merged.Folder == "" || merged.Folder == "Default" {
				if other.Folder != "" && other.Folder != "Default" {
					merged.Folder = other.Folder
				}
			}
			if other.KeyContent != "" || other.KeyPath != "" {
				merged.AuthType = model.AuthTypeKey
				if other.KeyContent != "" {
					merged.KeyContent = other.KeyContent
				}
				if other.KeyPath != "" {
					merged.KeyPath = other.KeyPath
				}
			}
			if merged.Password == "" && other.Password != "" {
				merged.Password = other.Password
			}
			if merged.Passphrase == "" && other.Passphrase != "" {
				merged.Passphrase = other.Passphrase
			}
			if merged.ProxyJump == "" && other.ProxyJump != "" {
				merged.ProxyJump = other.ProxyJump
			}
			if merged.InitialCommand == "" && other.InitialCommand != "" {
				merged.InitialCommand = other.InitialCommand
			}
			if merged.TerminalFont == "" && other.TerminalFont != "" {
				merged.TerminalFont = other.TerminalFont
			}
			if merged.TerminalTheme == "" && other.TerminalTheme != "" {
				merged.TerminalTheme = other.TerminalTheme
			}
			tagSet := make(map[string]bool)
			for _, t := range merged.Tags {
				tagSet[t] = true
			}
			for _, t := range other.Tags {
				if !tagSet[t] {
					merged.Tags = append(merged.Tags, t)
					tagSet[t] = true
				}
			}
			if other.UpdatedAt.After(merged.UpdatedAt) {
				merged.UpdatedAt = other.UpdatedAt
			}
		}

		for _, oldID := range oldIDs {
			if _, err := tx.Exec("DELETE FROM sessions WHERE id = ?", oldID); err != nil {
				return err
			}
		}

		tagsJSON, _ := json.Marshal(merged.Tags)
		createdAtStr := merged.CreatedAt.Format(time.RFC3339)
		if createdAtStr == "" {
			createdAtStr = time.Now().Format(time.RFC3339)
		}
		updatedAtStr := merged.UpdatedAt.Format(time.RFC3339)
		if updatedAtStr == "" {
			updatedAtStr = time.Now().Format(time.RFC3339)
		}

		pw, key, pp, err := s.encryptSecrets(&merged)
		if err != nil {
			return err
		}

		_, err = tx.Exec(`
			INSERT INTO sessions (
				id, name, folder, protocol, host, port, username, auth_type,
				password, key_path, key_content, passphrase, proxy_jump,
				initial_command, terminal_font, terminal_theme, tags, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				folder = excluded.folder,
				protocol = excluded.protocol,
				host = excluded.host,
				port = excluded.port,
				username = excluded.username,
				auth_type = excluded.auth_type,
				password = excluded.password,
				key_path = excluded.key_path,
				key_content = excluded.key_content,
				passphrase = excluded.passphrase,
				proxy_jump = excluded.proxy_jump,
				initial_command = excluded.initial_command,
				terminal_font = excluded.terminal_font,
				terminal_theme = excluded.terminal_theme,
				tags = excluded.tags,
				updated_at = excluded.updated_at
		`,
			merged.ID, merged.Name, merged.Folder, string(merged.Protocol), merged.Host, merged.Port,
			merged.Username, string(merged.AuthType), pw, merged.KeyPath, key,
			pp, merged.ProxyJump, merged.InitialCommand, merged.TerminalFont,
			merged.TerminalTheme, string(tagsJSON), createdAtStr, updatedAtStr,
		)
		if err != nil {
			return err
		}
	}

	_, err = tx.Exec("INSERT INTO settings (key, value) VALUES ('migration_dedup_v1', 'true') ON CONFLICT(key) DO UPDATE SET value = 'true'")
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) GetAllSessions() ([]model.Session, error) {
	rows, err := s.db.Query(`
		SELECT ` + sessionColumns + `
		FROM sessions
		ORDER BY folder ASC, name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sessions := make([]model.Session, 0)
	for rows.Next() {
		sess, err := s.scanSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, *sess)
	}

	return sessions, rows.Err()
}

func (s *Store) GetSession(id string) (*model.Session, error) {
	row := s.db.QueryRow(`
		SELECT `+sessionColumns+`
		FROM sessions
		WHERE id = ?
	`, id)
	return s.scanSession(row)
}

// SaveSession inserts or updates a session. Credential fields are always encrypted before
// reaching SQLite. If a field equals a masking placeholder (e.g. "********" or
// "[REDACTED_PRIVATE_KEY]" sent back by the UI when editing without re-typing the secret),
// the existing stored value is preserved.
func (s *Store) SaveSession(sess *model.Session) error {
	if model.IsMaskedPlaceholder(sess.Password) || model.IsMaskedPlaceholder(sess.KeyContent) || model.IsMaskedPlaceholder(sess.Passphrase) {
		existing, err := s.GetSession(sess.ID)
		if err == nil && existing != nil {
			if model.IsMaskedPlaceholder(sess.Password) {
				sess.Password = existing.Password
			}
			if model.IsMaskedPlaceholder(sess.KeyContent) {
				sess.KeyContent = existing.KeyContent
			}
			if model.IsMaskedPlaceholder(sess.Passphrase) {
				sess.Passphrase = existing.Passphrase
			}
		} else {
			if model.IsMaskedPlaceholder(sess.Password) {
				sess.Password = ""
			}
			if model.IsMaskedPlaceholder(sess.KeyContent) {
				sess.KeyContent = ""
			}
			if model.IsMaskedPlaceholder(sess.Passphrase) {
				sess.Passphrase = ""
			}
		}
	}

	pw, key, pp, err := s.encryptSecrets(sess)
	if err != nil {
		return err
	}
	tagsJSON, _ := json.Marshal(sess.Tags)
	now := time.Now().Format(time.RFC3339)

	query := `
		INSERT INTO sessions (
			id, name, folder, protocol, host, port, username, auth_type,
			password, key_path, key_content, passphrase, proxy_jump,
			initial_command, terminal_font, terminal_theme, tags, strict_host_key_checking,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			folder = excluded.folder,
			protocol = excluded.protocol,
			host = excluded.host,
			port = excluded.port,
			username = excluded.username,
			auth_type = excluded.auth_type,
			password = excluded.password,
			key_path = excluded.key_path,
			key_content = excluded.key_content,
			passphrase = excluded.passphrase,
			proxy_jump = excluded.proxy_jump,
			initial_command = excluded.initial_command,
			terminal_font = excluded.terminal_font,
			terminal_theme = excluded.terminal_theme,
			tags = excluded.tags,
			strict_host_key_checking = excluded.strict_host_key_checking,
			updated_at = excluded.updated_at
	`

	_, err = s.db.Exec(query,
		sess.ID, sess.Name, sess.Folder, string(sess.Protocol), sess.Host, sess.Port,
		sess.Username, string(sess.AuthType), pw, sess.KeyPath, key,
		pp, sess.ProxyJump, sess.InitialCommand, sess.TerminalFont,
		sess.TerminalTheme, string(tagsJSON), sess.StrictHostKeyChecking, now, now,
	)
	return err
}

func (s *Store) DeleteSession(id string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE id = ?", id)
	return err
}

func (s *Store) ImportSessions(sessions []model.Session) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO sessions (
			id, name, folder, protocol, host, port, username, auth_type,
			password, key_path, key_content, passphrase, proxy_jump,
			initial_command, terminal_font, terminal_theme, tags, strict_host_key_checking,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = CASE WHEN sessions.name != '' AND sessions.name != sessions.host THEN sessions.name ELSE excluded.name END,
			folder = CASE WHEN excluded.folder != '' THEN excluded.folder ELSE sessions.folder END,
			host = excluded.host,
			port = excluded.port,
			username = excluded.username,
			auth_type = CASE WHEN excluded.key_content != '' OR excluded.key_path != '' THEN 'key' ELSE excluded.auth_type END,
			password = CASE WHEN excluded.password != '' THEN excluded.password ELSE sessions.password END,
			key_path = CASE WHEN excluded.key_path != '' THEN excluded.key_path ELSE sessions.key_path END,
			key_content = CASE WHEN excluded.key_content != '' THEN excluded.key_content ELSE sessions.key_content END,
			passphrase = CASE WHEN excluded.passphrase != '' THEN excluded.passphrase ELSE sessions.passphrase END,
			proxy_jump = CASE WHEN excluded.proxy_jump != '' THEN excluded.proxy_jump ELSE sessions.proxy_jump END,
			initial_command = CASE WHEN excluded.initial_command != '' THEN excluded.initial_command ELSE sessions.initial_command END,
			strict_host_key_checking = CASE WHEN excluded.strict_host_key_checking != '' THEN excluded.strict_host_key_checking ELSE sessions.strict_host_key_checking END,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	count := 0
	now := time.Now().Format(time.RFC3339)

	for i := range sessions {
		sess := &sessions[i]
		pw, key, pp, err := s.encryptSecrets(sess)
		if err != nil {
			return count, err
		}
		tagsJSON, _ := json.Marshal(sess.Tags)
		_, err = stmt.Exec(
			sess.ID, sess.Name, sess.Folder, string(sess.Protocol), sess.Host, sess.Port,
			sess.Username, string(sess.AuthType), pw, sess.KeyPath, key,
			pp, sess.ProxyJump, sess.InitialCommand, sess.TerminalFont,
			sess.TerminalTheme, string(tagsJSON), sess.StrictHostKeyChecking, now, now,
		)
		if err != nil {
			return count, err
		}
		count++
	}

	return count, tx.Commit()
}

func (s *Store) GetSetting(key string) (string, error) {
	var val string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return val, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, value)
	return err
}

func (s *Store) RenameFolder(oldName, newName string) error {
	_, err := s.db.Exec("UPDATE sessions SET folder = ? WHERE folder = ?", newName, oldName)
	return err
}

func (s *Store) UpdateSessionFolder(id, newFolder string) error {
	_, err := s.db.Exec("UPDATE sessions SET folder = ? WHERE id = ?", newFolder, id)
	return err
}

// UpdateSessionsFolder updates the category folder for multiple sessions in a single atomic transaction.
func (s *Store) UpdateSessionsFolder(ids []string, folder string) error {
	if len(ids) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("UPDATE sessions SET folder = ? WHERE id = ?")
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, id := range ids {
		if _, err := stmt.Exec(folder, id); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// DeleteFolder deletes a category folder. If deleteSessions is true, all sessions within the
// folder are deleted. If false, sessions are moved to the "Default" folder.
func (s *Store) DeleteFolder(folder string, deleteSessions bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if deleteSessions {
		if _, err := tx.Exec("DELETE FROM sessions WHERE folder = ?", folder); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec("UPDATE sessions SET folder = 'Default' WHERE folder = ?", folder); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// DeleteSessions deletes multiple sessions by their IDs in a single atomic transaction.
func (s *Store) DeleteSessions(ids []string) error {
	if len(ids) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("DELETE FROM sessions WHERE id = ?")
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, id := range ids {
		if _, err := stmt.Exec(id); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// ResolveSession resolves a session by exact ID, session Name, user@host, or Host IP/hostname.
func (s *Store) ResolveSession(hostOrID string) (*model.Session, error) {
	query := strings.TrimSpace(hostOrID)
	if query == "" {
		return nil, fmt.Errorf("host_or_id is required")
	}

	// 1. Direct ID match
	if sess, err := s.GetSession(query); err == nil && sess != nil {
		return sess, nil
	}

	sessions, err := s.GetAllSessions()
	if err != nil {
		return nil, err
	}

	lowerQuery := strings.ToLower(query)

	// 2. Exact case-insensitive Name match
	for i := range sessions {
		if strings.ToLower(strings.TrimSpace(sessions[i].Name)) == lowerQuery {
			return &sessions[i], nil
		}
	}

	// 3. Exact user@host or user@host:port match
	for i := range sessions {
		userHost := strings.ToLower(fmt.Sprintf("%s@%s", sessions[i].Username, sessions[i].Host))
		userHostPort := fmt.Sprintf("%s:%d", userHost, sessions[i].Port)
		if lowerQuery == userHost || lowerQuery == userHostPort {
			return &sessions[i], nil
		}
	}

	// 4. Exact case-insensitive Host match
	for i := range sessions {
		if strings.ToLower(strings.TrimSpace(sessions[i].Host)) == lowerQuery {
			return &sessions[i], nil
		}
	}

	return nil, fmt.Errorf("no saved session found matching %q", hostOrID)
}

// RecordAuditLog inserts an MCP/API invocation record into mcp_audit_logs.
func (s *Store) RecordAuditLog(entry model.MCPAuditEntry) error {
	ts := entry.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	if entry.Transport == "" {
		entry.Transport = "stdio"
	}
	if entry.Status == "" {
		entry.Status = "ok"
	}
	if entry.Actor == "" {
		entry.Actor = entry.Transport
	}
	_, err := s.db.Exec(`
		INSERT INTO mcp_audit_logs (timestamp, transport, tool_name, target_host, session_id, summary, status, duration_ms, actor, client_ip, error_message, exit_code, bytes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, ts.Format(time.RFC3339), entry.Transport, entry.ToolName, entry.TargetHost, entry.SessionID, entry.Summary, entry.Status, entry.DurationMs, entry.Actor, entry.ClientIP, entry.ErrorMessage, int(entry.ExitCode), entry.Bytes)
	return err
}

// GetAuditLogs retrieves the most recent MCP/API audit log entries up to limit.
func (s *Store) GetAuditLogs(limit int) ([]model.MCPAuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, timestamp, transport, tool_name, target_host, session_id, summary, status, duration_ms, actor, client_ip, error_message, exit_code, bytes
		FROM mcp_audit_logs
		ORDER BY id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]model.MCPAuditEntry, 0)
	for rows.Next() {
		var e model.MCPAuditEntry
		var tsStr string
		if err := rows.Scan(&e.ID, &tsStr, &e.Transport, &e.ToolName, &e.TargetHost, &e.SessionID, &e.Summary, &e.Status, &e.DurationMs, &e.Actor, &e.ClientIP, &e.ErrorMessage, &e.ExitCode, &e.Bytes); err != nil {
			return nil, err
		}
		e.Timestamp, _ = time.Parse(time.RFC3339, tsStr)
		entries = append(entries, e)
	}
	return entries, nil
}
