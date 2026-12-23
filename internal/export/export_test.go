package export

import (
	"encoding/json"
	"strings"
	"testing"

	"binome/internal/model"
)

func sampleSessions() []model.Session {
	return []model.Session{
		{
			ID:         "sess-1",
			Name:       "rpi-gateway",
			Folder:     "Homelab",
			Protocol:   model.ProtocolSSH,
			Host:       "192.168.0.7",
			Port:       22,
			Username:   "root",
			KeyPath:    "/home/user/.ssh/id_rsa",
			Password:   "secretpass",
			KeyContent: "---BEGIN RSA---",
			ProxyJump:  "bastion",
		},
		{
			ID:             "sess-2",
			Name:           "web-worker",
			Folder:         "Production/Cloud",
			Protocol:       model.ProtocolSSH,
			Host:           "10.0.1.20",
			Port:           2222,
			Username:       "ubuntu",
			Password:       "supersecret",
			InitialCommand: "tmux attach",
		},
		{
			ID:       "sess-3",
			Name:     "win-desktop",
			Folder:   "Work",
			Protocol: model.ProtocolRDP,
			Host:     "192.168.0.100",
			Port:     3389,
			Username: "Administrator",
		},
	}
}

func TestExportSSHConfig(t *testing.T) {
	sessions := sampleSessions()

	// With keys stripped
	outClean := SSHConfig(sessions, true)
	if strings.Contains(outClean, "secretpass") {
		t.Errorf("expected secretpass to be stripped")
	}
	if strings.Contains(outClean, "IdentityFile") {
		t.Errorf("expected IdentityFile to be stripped when stripKeys is true")
	}
	if !strings.Contains(outClean, "Host rpi-gateway") {
		t.Errorf("expected Host rpi-gateway in ssh config")
	}
	if !strings.Contains(outClean, "Port 2222") {
		t.Errorf("expected Port 2222 in ssh config")
	}
	if !strings.Contains(outClean, "ProxyJump bastion") {
		t.Errorf("expected ProxyJump bastion in ssh config")
	}
	if strings.Contains(outClean, "Host win-desktop") {
		t.Errorf("did not expect RDP session in ssh config")
	}

	// With keys kept
	outWithKeys := SSHConfig(sessions, false)
	if !strings.Contains(outWithKeys, "IdentityFile /home/user/.ssh/id_rsa") {
		t.Errorf("expected IdentityFile when stripKeys is false")
	}
}

func TestExportMobaIni(t *testing.T) {
	sessions := sampleSessions()

	out := MobaIni(sessions, true)
	if !strings.Contains(out, "[Bookmarks]") {
		t.Errorf("expected [Bookmarks] header")
	}
	if !strings.Contains(out, "SubRep=Homelab") {
		t.Errorf("expected SubRep=Homelab")
	}
	if !strings.Contains(out, "SubRep=Production\\Cloud") {
		t.Errorf("expected SubRep=Production\\Cloud with backslash")
	}
	if !strings.Contains(out, "rpi-gateway=#109#0%192.168.0.7%22%root%") {
		t.Errorf("expected rpi-gateway moba bookmark definition")
	}
	if !strings.Contains(out, "win-desktop=#1#0%192.168.0.100%3389%Administrator%") {
		t.Errorf("expected win-desktop RDP moba bookmark definition (#1#)")
	}
}

func TestExportJSONBackup(t *testing.T) {
	sessions := sampleSessions()

	bytes, err := JSONBackup(sessions, true)
	if err != nil {
		t.Fatalf("JSONBackup failed: %v", err)
	}

	var meta ExportMetadata
	if err := json.Unmarshal(bytes, &meta); err != nil {
		t.Fatalf("failed to unmarshal exported JSON: %v", err)
	}

	if meta.Count != 3 {
		t.Errorf("expected count 3, got %d", meta.Count)
	}
	if meta.Version != "1.0" {
		t.Errorf("expected version 1.0, got %s", meta.Version)
	}
	for _, s := range meta.Sessions {
		if s.Password != "" || s.KeyContent != "" {
			t.Errorf("session %s still contains sensitive credentials", s.Name)
		}
	}
}

func TestFilterSessions(t *testing.T) {
	sessions := sampleSessions()

	homelab := FilterSessions(sessions, "Homelab")
	if len(homelab) != 1 || homelab[0].Name != "rpi-gateway" {
		t.Errorf("expected 1 session in Homelab, got %d", len(homelab))
	}

	all := FilterSessions(sessions, "")
	if len(all) != 3 {
		t.Errorf("expected all 3 sessions, got %d", len(all))
	}
}
