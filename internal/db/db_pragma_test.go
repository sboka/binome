package db

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"binome/internal/model"
)

func TestPragmasOnEveryPooledConnection(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "pragmas.db"))
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	c1, err := store.db.Conn(ctx)
	if err != nil {
		t.Fatalf("failed to acquire first connection: %v", err)
	}
	defer c1.Close()
	c2, err := store.db.Conn(ctx)
	if err != nil {
		t.Fatalf("failed to acquire second connection: %v", err)
	}
	defer c2.Close()

	if c1 == c2 {
		t.Skip("pool reused the same connection handle")
	}

	for i, c := range []*sql.Conn{c1, c2} {
		var busy int
		if err := c.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
			t.Fatalf("connection %d: failed to read busy_timeout: %v", i, err)
		}
		if busy != 5000 {
			t.Fatalf("connection %d: expected busy_timeout 5000, got %d", i, busy)
		}
		var mode string
		if err := c.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
			t.Fatalf("connection %d: failed to read journal_mode: %v", i, err)
		}
		if !strings.EqualFold(mode, "wal") {
			t.Fatalf("connection %d: expected journal_mode wal, got %s", i, mode)
		}
		var fk int
		if err := c.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
			t.Fatalf("connection %d: failed to read foreign_keys: %v", i, err)
		}
		if fk != 1 {
			t.Fatalf("connection %d: expected foreign_keys 1, got %d", i, fk)
		}
	}
}

func TestConcurrentTokenWritesNoBusy(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "concurrent.db"))
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer store.Close()

	var wg sync.WaitGroup
	errCh := make(chan error, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := fmt.Sprintf("agent-%d", i)
			tok, _, err := store.CreateToken(name, []string{model.ScopeMCPRead}, nil)
			if err != nil {
				errCh <- fmt.Errorf("create token %d: %w", i, err)
				return
			}
			if _, _, err := store.RotateToken(tok.ID); err != nil {
				errCh <- fmt.Errorf("rotate token %d: %w", i, err)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		if strings.Contains(err.Error(), "database is locked") {
			t.Fatalf("SQLITE_BUSY under concurrent writes: %v", err)
		}
		t.Fatalf("concurrent write failed: %v", err)
	}

	tokens, err := store.ListTokens()
	if err != nil {
		t.Fatalf("failed to list tokens: %v", err)
	}
	if len(tokens) != 32 {
		t.Fatalf("expected 32 tokens, got %d", len(tokens))
	}
}
