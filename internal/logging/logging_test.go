package logging

import "testing"

func TestSetLevelAliases(t *testing.T) {
	var offAliases = []string{"off", "none", "silent", "quiet", "0"}
	for _, alias := range offAliases {
		if !SetLevel(alias) {
			t.Errorf("SetLevel rejected off alias %q", alias)
		}
		if Level() != LevelOff {
			t.Errorf("off alias %q set level %d", alias, Level())
		}
	}
	var errorAliases = []string{"error", "1"}
	for _, alias := range errorAliases {
		if !SetLevel(alias) {
			t.Errorf("SetLevel rejected error alias %q", alias)
		}
	}
	var warnAliases = []string{"warn", "warning", "2"}
	for _, alias := range warnAliases {
		if !SetLevel(alias) {
			t.Errorf("SetLevel rejected warn alias %q", alias)
		}
	}
	var infoAliases = []string{"info", "default", "3"}
	for _, alias := range infoAliases {
		if !SetLevel(alias) {
			t.Errorf("SetLevel rejected info alias %q", alias)
		}
	}
	var debugAliases = []string{"debug", "all", "verbose", "4"}
	for _, alias := range debugAliases {
		if !SetLevel(alias) {
			t.Errorf("SetLevel rejected debug alias %q", alias)
		}
	}
}

func TestSetLevelRejectsJunk(t *testing.T) {
	SetLevel("info")
	if SetLevel("bogus") {
		t.Errorf("SetLevel accepted unknown level \"bogus\"")
	}
	if Level() != LevelInfo {
		t.Errorf("rejected level should leave threshold at %d, got %d", LevelInfo, Level())
	}
}

func TestNumericThresholds(t *testing.T) {
	SetLevel("error")
	if Level() != LevelError {
		t.Errorf("error threshold mismatch")
	}
	SetLevel("debug")
	if Level() != LevelDebug {
		t.Errorf("debug threshold mismatch")
	}
}
