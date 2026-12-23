package sshconfig

import (
	"strings"
	"testing"
)

func TestParseSSHConfig(t *testing.T) {
	config := `
# Global defaults
Host *
    User defaultuser
    Port 22

Host beelink
    HostName 192.168.0.3
    User root

Host racknerd
    HostName 107.173.55.146
    User servicer
    Port 2222
    IdentityFile ~/.ssh/racknerd

Host bastion-jump
    HostName 192.168.0.100
    User jumpuser
    ProxyJump racknerd
`

	sessions, err := Parse(strings.NewReader(config))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(sessions) != 3 {
		t.Fatalf("expected 3 sessions, got %d", len(sessions))
	}

	// Test beelink
	s0 := sessions[0]
	if s0.Name != "beelink" || s0.Host != "192.168.0.3" || s0.Username != "root" || s0.Port != 22 {
		t.Errorf("beelink mismatch: %+v", s0)
	}

	// Test racknerd
	s1 := sessions[1]
	if s1.Name != "racknerd" || s1.Host != "107.173.55.146" || s1.Username != "servicer" || s1.Port != 2222 || s1.KeyPath != "~/.ssh/racknerd" {
		t.Errorf("racknerd mismatch: %+v", s1)
	}

	// Test bastion-jump
	s2 := sessions[2]
	if s2.Name != "bastion-jump" || s2.ProxyJump != "racknerd" {
		t.Errorf("bastion-jump mismatch: %+v", s2)
	}
}
