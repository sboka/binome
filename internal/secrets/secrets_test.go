package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCipherRoundTripAndIdempotency(t *testing.T) {
	c, err := LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if empty, err := c.Encrypt(""); err != nil || empty != "" {
		t.Fatalf("expected empty plaintext to stay empty, got %q (err=%v)", empty, err)
	}
	enc, err := c.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if !IsEncrypted(enc) || strings.Contains(enc, "hunter2") {
		t.Fatalf("expected prefixed ciphertext without plaintext, got %q", enc)
	}
	// Encrypting an already-encrypted value is idempotent (no double encryption).
	if again, err := c.Encrypt(enc); err != nil || again != enc {
		t.Fatalf("expected idempotent Encrypt, got %q (err=%v)", again, err)
	}
	dec, err := c.Decrypt(enc)
	if err != nil || dec != "hunter2" {
		t.Fatalf("Decrypt: got %q, err=%v", dec, err)
	}
	// Legacy unprefixed value passes through Decrypt unchanged so pre-migration rows can be read.
	if legacy, err := c.Decrypt("plain-legacy"); err != nil || legacy != "plain-legacy" {
		t.Fatalf("expected legacy value to pass through, got %q (err=%v)", legacy, err)
	}
}

func TestKeyFilePersistenceAndWrongKeyRejection(t *testing.T) {
	dir := t.TempDir()
	c1, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("first LoadOrCreate: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultKeyFileName)); err != nil {
		t.Fatalf("expected secret.key file to be created: %v", err)
	}
	enc, err := c1.Encrypt("private-key-material")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	// Reloading from the same directory must use the persisted key.
	c2, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("second LoadOrCreate: %v", err)
	}
	if c1.KeyID() != c2.KeyID() {
		t.Fatalf("key ID changed across reloads: %s != %s", c1.KeyID(), c2.KeyID())
	}
	if dec, err := c2.Decrypt(enc); err != nil || dec != "private-key-material" {
		t.Fatalf("Decrypt with reloaded key failed: %q, %v", dec, err)
	}

	// A different key must fail authentication with ErrDecrypt.
	other, err := LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatalf("other LoadOrCreate: %v", err)
	}
	if _, err := other.Decrypt(enc); err != ErrDecrypt {
		t.Fatalf("expected ErrDecrypt with wrong key, got %v", err)
	}
}
