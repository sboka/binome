package db

import (
	"path/filepath"
	"testing"
	"time"

	"binome/internal/model"
)

func TestTokenLifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_tokens.db")

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer store.Close()

	// 1. Create Token
	perms := []string{model.ScopeMCPRead, model.ScopeSSHExec}
	tok, rawToken, err := store.CreateToken("Test Agent", perms, nil)
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}
	if tok.ID == "" {
		t.Fatalf("expected non-empty ID")
	}
	if tok.Name != "Test Agent" {
		t.Fatalf("expected name 'Test Agent', got %s", tok.Name)
	}
	if rawToken == "" || len(rawToken) < 20 {
		t.Fatalf("expected valid raw token, got %s", rawToken)
	}

	// 2. Validate Token
	validTok, err := store.ValidateToken(rawToken)
	if err != nil {
		t.Fatalf("failed to validate token: %v", err)
	}
	if validTok.ID != tok.ID {
		t.Fatalf("expected token ID %s, got %s", tok.ID, validTok.ID)
	}
	if !validTok.HasPermission(model.ScopeMCPRead) {
		t.Fatalf("expected mcp:read permission")
	}
	if validTok.HasPermission(model.ScopeSFTPWrite) {
		t.Fatalf("did not expect sftp:write permission")
	}

	// 3. List Tokens
	tokens, err := store.ListTokens()
	if err != nil {
		t.Fatalf("failed to list tokens: %v", err)
	}
	if len(tokens) != 1 {
		t.Fatalf("expected 1 token, got %d", len(tokens))
	}

	// 4. Rotate Token
	rotatedTok, newRawToken, err := store.RotateToken(tok.ID)
	if err != nil {
		t.Fatalf("failed to rotate token: %v", err)
	}
	if newRawToken == rawToken {
		t.Fatalf("expected new raw token after rotation")
	}
	if rotatedTok.TokenPrefix == tok.TokenPrefix {
		t.Fatalf("expected updated prefix after rotation")
	}

	// Old token should now fail
	_, err = store.ValidateToken(rawToken)
	if err != ErrTokenNotFound {
		t.Fatalf("expected ErrTokenNotFound for rotated token, got %v", err)
	}

	// New token should succeed
	validRotated, err := store.ValidateToken(newRawToken)
	if err != nil {
		t.Fatalf("failed to validate newly rotated token: %v", err)
	}
	if validRotated.ID != tok.ID {
		t.Fatalf("expected same token ID after rotation")
	}

	// 5. Expiration Test
	expiredTime := time.Now().Add(-1 * time.Hour)
	expTok, expRaw, err := store.CreateToken("Expired Agent", []string{model.ScopeAdmin}, &expiredTime)
	if err != nil {
		t.Fatalf("failed to create expired token: %v", err)
	}
	_, err = store.ValidateToken(expRaw)
	if err != ErrTokenExpired {
		t.Fatalf("expected ErrTokenExpired, got %v", err)
	}

	// 6. Revocation Test
	if err := store.RevokeToken(expTok.ID); err != nil {
		t.Fatalf("failed to revoke token: %v", err)
	}

	// 7. Delete Test
	if err := store.DeleteToken(tok.ID); err != nil {
		t.Fatalf("failed to delete token: %v", err)
	}
	tokensAfterDelete, err := store.ListTokens()
	if err != nil {
		t.Fatalf("failed to list tokens: %v", err)
	}
	if len(tokensAfterDelete) != 1 { // Only expTok remains
		t.Fatalf("expected 1 token remaining, got %d", len(tokensAfterDelete))
	}
}
