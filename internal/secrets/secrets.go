// Package secrets provides authenticated encryption (AES-256-GCM) for credentials
// persisted in the Binôme SQLite database (session passwords, private keys, passphrases).
//
// Key resolution order (first match wins):
//  1. BINOME_SECRET_KEY       - raw key material: 32-byte base64/hex, or any passphrase (stretched with scrypt)
//  2. BINOME_SECRET_KEY_FILE  - path to a file containing the key material (e.g. a Docker secret)
//  3. <db dir>/secret.key     - auto-generated on first start with 0600 permissions
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/scrypt"
)

const (
	// Prefix marks a value as encrypted with format version 1.
	Prefix = "enc:v1:"

	// EnvKey holds raw key material.
	EnvKey = "BINOME_SECRET_KEY"
	// EnvKeyFile holds a path to a file containing key material.
	EnvKeyFile = "BINOME_SECRET_KEY_FILE"
	// DefaultKeyFileName is the auto-generated key file name stored next to the database.
	DefaultKeyFileName = "secret.key"

	keySize = 32
)

// ErrDecrypt is returned when a ciphertext cannot be authenticated with the active key.
var ErrDecrypt = errors.New("unable to decrypt stored secret: wrong or rotated encryption key")

// Cipher encrypts and decrypts individual string fields.
type Cipher struct {
	aead   cipher.AEAD
	source string
	keyID  string
}

// New constructs a Cipher from a 32-byte key.
func New(key []byte, source string) (*Cipher, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("encryption key must be %d bytes, got %d", keySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(key)
	return &Cipher{aead: aead, source: source, keyID: hex.EncodeToString(sum[:4])}, nil
}

// Source describes where the key was loaded from (never the key itself).
func (c *Cipher) Source() string { return c.source }

// KeyID returns a short, non-reversible fingerprint of the active key for diagnostics.
func (c *Cipher) KeyID() string { return c.keyID }

// IsEncrypted reports whether v carries the encrypted-value prefix.
func IsEncrypted(v string) bool { return strings.HasPrefix(v, Prefix) }

// Encrypt seals plaintext. Empty strings stay empty so "no secret" remains distinguishable.
// Already-encrypted values are returned unchanged.
func (c *Cipher) Encrypt(plaintext string) (string, error) {
	if plaintext == "" || IsEncrypted(plaintext) {
		return plaintext, nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("failed to generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), []byte(Prefix))
	return Prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a value produced by Encrypt. Legacy plaintext values (no prefix) are
// returned unchanged so pre-encryption databases keep working until migrated.
func (c *Cipher) Decrypt(value string) (string, error) {
	if !IsEncrypted(value) {
		return value, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, Prefix))
	if err != nil {
		return "", ErrDecrypt
	}
	ns := c.aead.NonceSize()
	if len(raw) < ns {
		return "", ErrDecrypt
	}
	plain, err := c.aead.Open(nil, raw[:ns], raw[ns:], []byte(Prefix))
	if err != nil {
		return "", ErrDecrypt
	}
	return string(plain), nil
}

// LoadOrCreate resolves the encryption key using env overrides or the key file in dataDir,
// generating a new random key file on first start.
func LoadOrCreate(dataDir string) (*Cipher, error) {
	rawEnv := strings.TrimSpace(os.Getenv(EnvKey))
	if rawEnv != "" {
		key, err := deriveKey(rawEnv)
		if err != nil {
			return nil, err
		}
		return New(key, "env:"+EnvKey)
	}

	rawFile := strings.TrimSpace(os.Getenv(EnvKeyFile))
	if rawFile != "" {
		b, err := os.ReadFile(rawFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read %s (%s): %w", EnvKeyFile, rawFile, err)
		}
		key, err := deriveKey(strings.TrimSpace(string(b)))
		if err != nil {
			return nil, err
		}
		return New(key, "file:"+rawFile)
	}

	if dataDir == "" {
		dataDir = "."
	}
	path := filepath.Join(dataDir, DefaultKeyFileName)
	b, err := os.ReadFile(path)
	if err == nil {
		key, err := deriveKey(strings.TrimSpace(string(b)))
		if err != nil {
			return nil, fmt.Errorf("invalid key file %s: %w", path, err)
		}
		return New(key, "file:"+path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("failed to read key file %s: %w", path, err)
	}

	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("failed to generate encryption key: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create key directory: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(key) + "\n"
	// O_EXCL prevents two processes (web + stdio MCP) racing to create different keys.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return LoadOrCreate(dataDir)
		}
		return nil, fmt.Errorf("failed to create key file %s: %w", path, err)
	}
	if _, err := f.WriteString(encoded); err != nil {
		f.Close()
		return nil, fmt.Errorf("failed to write key file %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return New(key, "generated:"+path)
}

// deriveKey accepts a 32-byte key encoded as base64 or hex, otherwise stretches the
// provided passphrase into a 32-byte key with scrypt.
func deriveKey(material string) ([]byte, error) {
	if material == "" {
		return nil, errors.New("encryption key material is empty")
	}
	if b, err := base64.StdEncoding.DecodeString(material); err == nil && len(b) == keySize {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(material); err == nil && len(b) == keySize {
		return b, nil
	}
	if b, err := hex.DecodeString(material); err == nil && len(b) == keySize {
		return b, nil
	}
	if len(material) < 12 {
		return nil, errors.New("encryption passphrase must be at least 12 characters (or a 32-byte base64/hex key)")
	}
	return scrypt.Key([]byte(material), []byte("binome-secret-key-v1"), 1<<15, 8, 1, keySize)
}
