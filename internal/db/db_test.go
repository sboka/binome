package db

import (
	"path/filepath"
	"testing"

	"binome/internal/model"
	"github.com/google/uuid"
)

func TestStoreOperations(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_moba.db")

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize db: %v", err)
	}
	defer store.Close()

	// Verify empty database returns non-nil empty slice (serializes to [] instead of null)
	emptySessions, err := store.GetAllSessions()
	if err != nil {
		t.Fatalf("GetAllSessions on empty db failed: %v", err)
	}
	if emptySessions == nil || len(emptySessions) != 0 {
		t.Fatalf("expected non-nil empty slice on fresh db, got %#v", emptySessions)
	}

	// Test SaveSession
	s1 := &model.Session{
		ID:       uuid.New().String(),
		Name:     "Test Server",
		Folder:   "Homelab",
		Protocol: model.ProtocolSSH,
		Host:     "192.168.0.100",
		Port:     22,
		Username: "root",
		AuthType: model.AuthTypeKey,
		KeyPath:  "~/.ssh/id_rsa",
		Tags:     []string{"cluster", "linux"},
	}

	if err := store.SaveSession(s1); err != nil {
		t.Fatalf("failed to save session: %v", err)
	}

	// Test GetAllSessions
	sessions, err := store.GetAllSessions()
	if err != nil {
		t.Fatalf("failed to get sessions: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}

	if sessions[0].Name != "Test Server" || sessions[0].Host != "192.168.0.100" || len(sessions[0].Tags) != 2 {
		t.Errorf("session data mismatch: %+v", sessions[0])
	}

	// Test Batch Import
	batch := []model.Session{
		{
			ID:       uuid.New().String(),
			Name:     "Host A",
			Folder:   "Group1",
			Protocol: model.ProtocolSSH,
			Host:     "10.0.0.1",
			Port:     22,
			Username: "admin",
		},
		{
			ID:       uuid.New().String(),
			Name:     "Host B",
			Folder:   "Group2",
			Protocol: model.ProtocolRDP,
			Host:     "10.0.0.2",
			Port:     3389,
			Username: "Administrator",
		},
	}

	imported, err := store.ImportSessions(batch)
	if err != nil {
		t.Fatalf("failed to import sessions: %v", err)
	}

	if imported != 2 {
		t.Fatalf("expected 2 imported, got %d", imported)
	}

	all, err := store.GetAllSessions()
	if err != nil {
		t.Fatalf("failed to get all sessions: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 total sessions, got %d", len(all))
	}

	// Test Delete
	if err := store.DeleteSession(s1.ID); err != nil {
		t.Fatalf("failed to delete session: %v", err)
	}

	afterDelete, _ := store.GetAllSessions()
	if len(afterDelete) != 2 {
		t.Fatalf("expected 2 sessions after delete, got %d", len(afterDelete))
	}

	// Test RenameFolder
	if err := store.RenameFolder("Group1", "RenamedGroup"); err != nil {
		t.Fatalf("failed to rename folder: %v", err)
	}
	sessAfterRename, err := store.GetSession(batch[0].ID)
	if err != nil || sessAfterRename.Folder != "RenamedGroup" {
		t.Fatalf("expected folder RenamedGroup, got %v (err: %v)", sessAfterRename.Folder, err)
	}

	// Test UpdateSessionFolder (moving a session)
	if err := store.UpdateSessionFolder(batch[0].ID, "MovedFolder"); err != nil {
		t.Fatalf("failed to update session folder: %v", err)
	}
	sessAfterMove, err := store.GetSession(batch[0].ID)
	if err != nil || sessAfterMove.Folder != "MovedFolder" {
		t.Fatalf("expected folder MovedFolder, got %v (err: %v)", sessAfterMove.Folder, err)
	}

	// Test Settings (GetSetting / SetSetting)
	val, err := store.GetSetting("folder_order")
	if err != nil {
		t.Fatalf("GetSetting failed: %v", err)
	}
	if val != "" {
		t.Fatalf("expected empty setting, got %q", val)
	}

	if err := store.SetSetting("folder_order", `["RenamedGroup","Group2"]`); err != nil {
		t.Fatalf("SetSetting failed: %v", err)
	}

	val, err = store.GetSetting("folder_order")
	if err != nil || val != `["RenamedGroup","Group2"]` {
		t.Fatalf("expected stored setting, got %q (err: %v)", val, err)
	}

	// Test DeleteFolder (without deleting sessions -> move to Default)
	if err := store.DeleteFolder("MovedFolder", false); err != nil {
		t.Fatalf("DeleteFolder without deleting sessions failed: %v", err)
	}
	sessAfterFolderDel, err := store.GetSession(batch[0].ID)
	if err != nil || sessAfterFolderDel.Folder != "Default" {
		t.Fatalf("expected session folder Default, got %v (err: %v)", sessAfterFolderDel.Folder, err)
	}

	// Test DeleteSessions (batch delete)
	if err := store.DeleteSessions([]string{batch[0].ID, batch[1].ID}); err != nil {
		t.Fatalf("DeleteSessions batch failed: %v", err)
	}
	remaining, err := store.GetAllSessions()
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 remaining sessions after batch delete, got %d", len(remaining))
	}
}

func TestMigrationDeduplicateSessions(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_legacy_dedup.db")

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize db: %v", err)
	}
	defer store.Close()

	// Clear migration setting to simulate a legacy database
	_, err = store.db.Exec("DELETE FROM settings WHERE key = 'migration_dedup_v1'")
	if err != nil {
		t.Fatalf("failed to clear migration setting: %v", err)
	}

	// Insert two duplicate legacy sessions for the same server with random UUIDs:
	// 1. From SSH config (generic name, Default folder)
	// 2. From MobaXterm (custom name "Raspberry Pi 5", folder "RaspberryPi", SSH key)
	legacyID1 := uuid.New().String()
	legacyID2 := uuid.New().String()

	_, err = store.db.Exec(`
		INSERT INTO sessions (id, name, folder, protocol, host, port, username, auth_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, datetime('now', '-2 hours'), datetime('now', '-2 hours'))
	`, legacyID1, "192.168.0.7", "Default", "ssh", "192.168.0.7", 22, "root", "password")
	if err != nil {
		t.Fatalf("failed to insert legacy session 1: %v", err)
	}

	_, err = store.db.Exec(`
		INSERT INTO sessions (id, name, folder, protocol, host, port, username, auth_type, key_path, tags, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now', '-1 hour'), datetime('now', '-1 hour'))
	`, legacyID2, "Raspberry Pi 5", "RaspberryPi", "ssh", "192.168.0.7", 22, "root", "key", "~/.ssh/id_rsa", `["homelab"]`)
	if err != nil {
		t.Fatalf("failed to insert legacy session 2: %v", err)
	}

	// Confirm 2 duplicate sessions exist before migration
	before, err := store.GetAllSessions()
	if err != nil || len(before) != 2 {
		t.Fatalf("expected 2 legacy sessions before migration, got %d (err: %v)", len(before), err)
	}

	// Run migration
	if err := store.migrateDeduplicateSessions(); err != nil {
		t.Fatalf("migrateDeduplicateSessions failed: %v", err)
	}

	// Verify deduplicated result
	after, err := store.GetAllSessions()
	if err != nil {
		t.Fatalf("GetAllSessions after migration failed: %v", err)
	}
	if len(after) != 1 {
		t.Fatalf("expected exactly 1 session after deduplication, got %d", len(after))
	}

	merged := after[0]
	expectedID := merged.DeterministicID()
	if merged.ID != expectedID {
		t.Errorf("expected merged ID %q, got %q", expectedID, merged.ID)
	}
	if merged.Name != "Raspberry Pi 5" {
		t.Errorf("expected merged Name 'Raspberry Pi 5', got %q", merged.Name)
	}
	if merged.Folder != "RaspberryPi" {
		t.Errorf("expected merged Folder 'RaspberryPi', got %q", merged.Folder)
	}
	if merged.AuthType != model.AuthTypeKey || merged.KeyPath != "~/.ssh/id_rsa" {
		t.Errorf("expected AuthType key with path '~/.ssh/id_rsa', got %v (%q)", merged.AuthType, merged.KeyPath)
	}
	if len(merged.Tags) != 1 || merged.Tags[0] != "homelab" {
		t.Errorf("expected merged tags ['homelab'], got %v", merged.Tags)
	}

	// Verify migration flag is set
	val, err := store.GetSetting("migration_dedup_v1")
	if err != nil || val != "true" {
		t.Errorf("expected migration_dedup_v1 to be 'true', got %q (err: %v)", val, err)
	}

	// Verify idempotency
	if err := store.migrateDeduplicateSessions(); err != nil {
		t.Fatalf("idempotent migration check failed: %v", err)
	}
	afterIdempotent, err := store.GetAllSessions()
	if err != nil || len(afterIdempotent) != 1 {
		t.Fatalf("expected still 1 session after second run, got %d", len(afterIdempotent))
	}
}

func TestAtRestEncryptionAndLegacyMigration(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "enc_test.db"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer store.Close()

	sess := &model.Session{
		ID:         "enc-test-1",
		Name:       "Encrypted Host",
		Host:       "10.0.0.50",
		Port:       22,
		Username:   "admin",
		Password:   "super-secret-password",
		KeyContent: "-----BEGIN OPENSSH PRIVATE KEY-----\nabc123\n-----END OPENSSH PRIVATE KEY-----",
		Passphrase: "key-passphrase-secret",
	}
	if err := store.SaveSession(sess); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	// 1. Raw SQLite columns MUST hold AES-GCM ciphertexts ("enc:v1:..."), never plaintext.
	var rawPW, rawKey, rawPP string
	if err := store.db.QueryRow("SELECT password, key_content, passphrase FROM sessions WHERE id = ?", sess.ID).
		Scan(&rawPW, &rawKey, &rawPP); err != nil {
		t.Fatalf("raw query: %v", err)
	}
	for _, v := range []string{rawPW, rawKey, rawPP} {
		if len(v) < 8 || v[:7] != "enc:v1:" {
			t.Fatalf("expected raw column to start with enc:v1:, got %q", v)
		}
	}
	if rawPW == sess.Password || rawKey == sess.KeyContent || rawPP == sess.Passphrase {
		t.Fatalf("plaintext credential leaked into SQLite")
	}

	// 2. GetSession decrypts transparently.
	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.Password != "super-secret-password" || got.Passphrase != "key-passphrase-secret" {
		t.Fatalf("decrypted credentials mismatch: %+v", got)
	}

	// 3. Saving a session with masked placeholders ("********", "[REDACTED_PRIVATE_KEY]") preserves the stored secrets.
	edited := got.Masked()
	edited.Name = "Renamed Encrypted Host"
	if err := store.SaveSession(&edited); err != nil {
		t.Fatalf("SaveSession with masked placeholders: %v", err)
	}
	afterEdit, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatalf("GetSession after edit: %v", err)
	}
	if afterEdit.Name != "Renamed Encrypted Host" || afterEdit.Password != "super-secret-password" || afterEdit.KeyContent != sess.KeyContent {
		t.Fatalf("expected masked save to preserve secrets, got %+v", afterEdit)
	}

	// 4. Legacy plaintext row inserted directly is encrypted on migrateEncryptSecrets.
	_, err = store.db.Exec(`
		INSERT INTO sessions (id, name, host, port, username, password, created_at, updated_at)
		VALUES ('legacy-plain', 'Legacy', '10.0.0.51', 22, 'root', 'plaintext-legacy-pw', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`)
	if err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	if err := store.migrateEncryptSecrets(); err != nil {
		t.Fatalf("migrateEncryptSecrets: %v", err)
	}
	if err := store.db.QueryRow("SELECT password FROM sessions WHERE id = 'legacy-plain'").Scan(&rawPW); err != nil {
		t.Fatalf("select migrated row: %v", err)
	}
	if len(rawPW) < 8 || rawPW[:7] != "enc:v1:" {
		t.Fatalf("expected legacy plaintext password to be migrated to enc:v1:, got %q", rawPW)
	}
	legacySess, err := store.GetSession("legacy-plain")
	if err != nil || legacySess.Password != "plaintext-legacy-pw" {
		t.Fatalf("expected migrated session to decrypt to original password, got %+v (err=%v)", legacySess, err)
	}
}

func TestBootstrapAuthAndKnownHosts(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "auth_kh_test.db"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer store.Close()

	user, genPass, err := store.BootstrapOrLoadAuth("")
	if err != nil {
		t.Fatalf("BootstrapOrLoadAuth: %v", err)
	}
	if user != "admin" || genPass == "" {
		t.Fatalf("expected first-run generated password for admin, got user=%q pass=%q", user, genPass)
	}
	if !store.VerifyAdminCredentials("admin", genPass) {
		t.Fatalf("expected generated credentials to verify")
	}
	if store.VerifyAdminCredentials("admin", "wrong-password") {
		t.Fatalf("unexpected verification with wrong password")
	}
	// Second startup must NOT regenerate the password.
	_, genPass2, err := store.BootstrapOrLoadAuth("")
	if err != nil || genPass2 != "" {
		t.Fatalf("expected empty generatedPass on second startup, got %q (err=%v)", genPass2, err)
	}

	// Known hosts CRUD.
	if err := store.SaveKnownHost("192.168.1.10", 22, "ssh-ed25519", "AAAAC3NzaC1lZDI1NTE5AAAA", "SHA256:testfp"); err != nil {
		t.Fatalf("SaveKnownHost: %v", err)
	}
	kh, err := store.GetKnownHost("192.168.1.10", 22, "ssh-ed25519")
	if err != nil || kh == nil || kh.Fingerprint != "SHA256:testfp" {
		t.Fatalf("GetKnownHost: %+v, err=%v", kh, err)
	}
	n, err := store.DeleteKnownHostsByEndpoint("192.168.1.10", 22)
	if err != nil || n != 1 {
		t.Fatalf("DeleteKnownHostsByEndpoint: n=%d, err=%v", n, err)
	}
}
