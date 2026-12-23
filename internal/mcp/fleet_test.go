package mcp

// Fleet-scale concurrency harness. Run with BINOME_FLEET_TEST=1.
// Two concurrent workers hammer each mock SSH session; the SSH client pool must
// dial exactly one connection per session (no duplicate dials under concurrency).

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"binome/internal/model"
)

const fleetSessions = 8
const fleetCallsPerWorker = 250
const fleetWorkersPerSession = 2

func TestFleetConcurrency(t *testing.T) {
	if os.Getenv("BINOME_FLEET_TEST") != "1" {
		t.Skip("set BINOME_FLEET_TEST=1 to run the fleet-scale harness")
	}

	srv, store := setupTestMCPServer(t, Guardrails{})

	for i := range fleetSessions {
		port, cleanup := startMockSSHServer(t)
		defer cleanup()

		sess := &model.Session{
			ID:       fmt.Sprintf("fleet-%d", i),
			Name:     fmt.Sprintf("fleet-%d", i),
			Host:     "127.0.0.1",
			Port:     port,
			Username: "fleetuser",
			AuthType: model.AuthTypePassword,
			Password: "fleetpass",
		}
		fmt.Println(fmt.Sprintf("saved %d %d", i, port))
		if err := store.SaveSession(sess); err != nil {
			t.Fatalf("save fleet session %d: %v", i, err)
		}
	}

	resOK := make(chan bool)
	probErr := make(chan string)
	total := fleetSessions * fleetWorkersPerSession * fleetCallsPerWorker

	for i := range fleetSessions {
		name := fmt.Sprintf("fleet-%d", i)
		for w := range fleetWorkersPerSession {
			_ = w
			go func(target string) {
				for c := range fleetCallsPerWorker {
					_ = c
					_, err := srv.InvokeToolWithContext(context.Background(), "stdio", "ssh_exec", map[string]interface{}{"host_or_id": target, "command": "uptime", "timeout_seconds": 5})
					if err != nil {
						probErr <- fmt.Sprintf("target %s err %v", target, err)
					} else {
						resOK <- true
					}
				}
			}(name)
		}
	}

	ok := 0
	failed := 0
	for k := range total {
		_ = k
		select {
		case <-resOK:
			ok = ok + 1
		case msg := <-probErr:
			fmt.Println(msg)
			failed = failed + 1
		case <-time.After(180 * time.Second):
			t.Errorf("fleet harness timed out")
			return
		}
	}
	if failed > 0 || ok != total {
		t.Errorf("fleet concurrency: %d of %d calls failed", failed, total)
	}

	dials := srv.Pool().DialCount()
	if dials != int64(fleetSessions) {
		t.Errorf("SSH pool dialed %d connections for %d sessions: duplicate dials", dials, fleetSessions)
	}
}
