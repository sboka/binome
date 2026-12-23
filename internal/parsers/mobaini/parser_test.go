package mobaini

import (
	"strings"
	"testing"

	"binome/internal/model"
)

func TestParseMobaIni(t *testing.T) {
	iniContent := `
[Bookmarks]
SubRep=Servers
ansible=#109#0%192.168.0.22%22%root%%-1%-1%%%%%0%0%0%%%-1%0%0%0%%1080%%0%0%1%%0%%%%0%-1%-1%0#MobaFont%10%0%0%-1%15%236,236,236%30,30,30%180,180,192%0%-1%0%%xterm%-1%0%_Std_Colors_0_%80%24%0%1%-1%<none>%%0%0%-1%0%#0# #-1
beelink=#109#0%192.168.0.3%22%root%%-1%-1%%%%%0%0%0%%%-1%0%0%0%%1080%%0%0%1%%0%%%%0%-1%-1%0#MobaFont%10%0%0%-1%15%236,236,236%30,30,30%180,180,192%0%-1%0%%xterm%-1%0%_Std_Colors_0_%80%24%0%1%-1%<none>%%0%0%-1%0%#0#tynicluster #-1
racknerd=#109#0%107.173.55.146%2222%servicer%%-1%-1%%%%%0%0%0%_ProfileDir_\.ssh\racknerd%%-1%0%0%0%%1080%%0%0%1%%0%%%%0%-1%-1%0#MobaFont%10%0%0%-1%15%236,236,236%30,30,30%180,180,192%0%-1%0%%xterm%-1%0%_Std_Colors_0_%80%24%0%1%-1%<none>%%0%0%-1%0%#0# #-1
`

	sessions, err := Parse(strings.NewReader(iniContent))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(sessions) != 3 {
		t.Fatalf("expected 3 sessions, got %d", len(sessions))
	}

	// Test ansible
	s0 := sessions[0]
	if s0.Name != "ansible" || s0.Host != "192.168.0.22" || s0.Username != "root" || s0.Port != 22 || s0.Protocol != model.ProtocolSSH {
		t.Errorf("ansible mismatch: %+v", s0)
	}

	// Test beelink with folder
	s1 := sessions[1]
	if s1.Name != "beelink" || s1.Host != "192.168.0.3" || s1.Folder != "Servers/tynicluster" {
		t.Errorf("beelink mismatch: %+v", s1)
	}

	// Test racknerd with port 2222 and key path
	s2 := sessions[2]
	if s2.Name != "racknerd" || s2.Host != "107.173.55.146" || s2.Port != 2222 || s2.Username != "servicer" || s2.KeyPath != "~/.ssh/racknerd" || s2.AuthType != model.AuthTypeKey {
		t.Errorf("racknerd mismatch: %+v", s2)
	}
}
