package logging

// Package logging provides leveled logging for Binôme servers.
// The threshold is set from the LOG_LEVEL environment variable / --log-level flag:
// off (0) < error (1) < warn (2) < info (3, default) < debug (4).

import (
	"log"
	"strings"
)

const (
	LevelOff   = 0
	LevelError = 1
	LevelWarn  = 2
	LevelInfo  = 3
	LevelDebug = 4
)

var currentLevel = LevelInfo

// SetLevel parses a level name ("off"|"error"|"warn"|"info"|"debug", numeric 0-4
// aliases accepted) and returns false when the name is unrecognized.
func SetLevel(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "off", "none", "silent", "quiet", "0":
		currentLevel = LevelOff
	case "error", "1":
		// Errors and fatal conditions only.
		currentLevel = LevelError
	case "warn", "warning", "2":
		currentLevel = LevelWarn
	case "info", "default", "3":
		currentLevel = LevelInfo
	case "debug", "all", "verbose", "4":
		currentLevel = LevelDebug
	default:
		return false
	}
	return true
}

func Level() int {
	// Returns the active threshold.
	return currentLevel
}

func Errorf(format string, args ...any) {
	if currentLevel >= LevelError {
		log.Printf(format, args...)
	}
}

func Warnf(format string, args ...any) {
	if currentLevel >= LevelWarn {
		log.Printf(format, args...)
	}
}

func Infof(format string, args ...any) {
	if currentLevel >= LevelInfo {
		log.Printf(format, args...)
	}
}

func Debugf(format string, args ...any) {
	if currentLevel >= LevelDebug {
		log.Printf(format, args...)
	}
}
