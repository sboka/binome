package model

import (
	"testing"
	"time"
)

func TestDeterministicID_Stability(t *testing.T) {
	s1 := Session{
		Protocol: ProtocolSSH,
		Username: "admin",
		Host:     "192.168.1.50",
		Port:     22,
	}

	id1 := s1.DeterministicID()
	id2 := s1.DeterministicID()

	if id1 == "" {
		t.Fatal("expected non-empty deterministic ID")
	}
	if id1 != id2 {
		t.Fatalf("expected identical IDs for same session, got %s and %s", id1, id2)
	}
}

func TestDeterministicID_CaseInsensitivity(t *testing.T) {
	sUpper := Session{
		Protocol: ProtocolSSH,
		Username: "admin",
		Host:     "SERVER.LOCAL.INTERNAL",
		Port:     22,
	}
	sLower := Session{
		Protocol: ProtocolSSH,
		Username: "admin",
		Host:     "server.local.internal",
		Port:     22,
	}

	if sUpper.DeterministicID() != sLower.DeterministicID() {
		t.Errorf("expected case-insensitive host matching, got %s vs %s",
			sUpper.DeterministicID(), sLower.DeterministicID())
	}
}

func TestDeterministicID_DefaultPorts(t *testing.T) {
	tests := []struct {
		name         string
		proto        Protocol
		port         int
		expectedPort int
	}{
		{"ssh zero port defaults to 22", ProtocolSSH, 0, 22},
		{"empty proto defaults to 22", "", 0, 22},
		{"rdp zero port defaults to 3389", ProtocolRDP, 0, 3389},
		{"vnc zero port defaults to 5900", ProtocolVNC, 0, 5900},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sZero := Session{
				Protocol: tt.proto,
				Username: "user",
				Host:     "host1",
				Port:     tt.port,
			}
			sExplicit := Session{
				Protocol: tt.proto,
				Username: "user",
				Host:     "host1",
				Port:     tt.expectedPort,
			}
			if sZero.DeterministicID() != sExplicit.DeterministicID() {
				t.Errorf("expected ID for port 0 to equal explicit port %d, got %s != %s",
					tt.expectedPort, sZero.DeterministicID(), sExplicit.DeterministicID())
			}
		})
	}
}

func TestDeterministicID_Uniqueness(t *testing.T) {
	s1 := Session{Protocol: ProtocolSSH, Username: "root", Host: "10.0.0.1", Port: 22}
	s2 := Session{Protocol: ProtocolSSH, Username: "admin", Host: "10.0.0.1", Port: 22}
	s3 := Session{Protocol: ProtocolSSH, Username: "root", Host: "10.0.0.2", Port: 22}
	s4 := Session{Protocol: ProtocolSSH, Username: "root", Host: "10.0.0.1", Port: 2222}

	ids := map[string]string{
		"s1": s1.DeterministicID(),
		"s2": s2.DeterministicID(),
		"s3": s3.DeterministicID(),
		"s4": s4.DeterministicID(),
	}

	seen := make(map[string]string)
	for name, id := range ids {
		if other, exists := seen[id]; exists {
			t.Errorf("collision between %s and %s for ID %s", name, other, id)
		}
		seen[id] = name
	}
}

func TestSession_Masked(t *testing.T) {
	now := time.Now()
	original := Session{
		ID:             "test-id-123",
		Name:           "Production Database",
		Folder:         "Database/Primary",
		Protocol:       ProtocolSSH,
		Host:           "db.internal",
		Port:           22,
		Username:       "postgres",
		AuthType:       AuthTypeKey,
		Password:       "SuperSecretPassword123!",
		KeyPath:        "/home/user/.ssh/id_rsa",
		KeyContent:     "-----BEGIN OPENSSH PRIVATE KEY-----\nMIIEowIBAAKCAQEA...\n-----END OPENSSH PRIVATE KEY-----",
		Passphrase:     "KeyPassphrase456!",
		ProxyJump:      "bastion.internal",
		InitialCommand: "docker ps",
		TerminalFont:   "Fira Code",
		TerminalTheme:  "Nord",
		Tags:           []string{"db", "prod"},
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	masked := original.Masked()

	// Sensitive fields must be masked
	if masked.Password != "********" {
		t.Errorf("expected masked password '********', got '%s'", masked.Password)
	}
	if masked.KeyContent != "[REDACTED_PRIVATE_KEY]" {
		t.Errorf("expected masked key content '[REDACTED_PRIVATE_KEY]', got '%s'", masked.KeyContent)
	}
	if masked.Passphrase != "********" {
		t.Errorf("expected masked passphrase '********', got '%s'", masked.Passphrase)
	}

	// Non-sensitive fields must remain intact
	if masked.ID != original.ID {
		t.Errorf("expected ID to be preserved, got '%s'", masked.ID)
	}
	if masked.Name != original.Name {
		t.Errorf("expected Name to be preserved, got '%s'", masked.Name)
	}
	if masked.Folder != original.Folder {
		t.Errorf("expected Folder to be preserved, got '%s'", masked.Folder)
	}
	if masked.Host != original.Host {
		t.Errorf("expected Host to be preserved, got '%s'", masked.Host)
	}
	if masked.KeyPath != original.KeyPath {
		t.Errorf("expected KeyPath to be preserved, got '%s'", masked.KeyPath)
	}
	if masked.ProxyJump != original.ProxyJump {
		t.Errorf("expected ProxyJump to be preserved, got '%s'", masked.ProxyJump)
	}

	// Original session must not be modified (value receiver)
	if original.Password != "SuperSecretPassword123!" {
		t.Errorf("expected original session to remain unmutated")
	}

	// Test blank credentials remain blank
	blankSession := Session{
		ID:       "blank-test",
		Username: "user",
		Host:     "host",
	}
	blankMasked := blankSession.Masked()
	if blankMasked.Password != "" || blankMasked.KeyContent != "" || blankMasked.Passphrase != "" {
		t.Errorf("expected empty fields to remain empty when masked")
	}
}
