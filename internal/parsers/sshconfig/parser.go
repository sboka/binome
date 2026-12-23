package sshconfig

import (
	"bufio"
	"io"
	"strconv"
	"strings"
	"time"

	"binome/internal/model"
)

// Parse reads an OpenSSH client configuration and returns parsed sessions.
func Parse(r io.Reader) ([]model.Session, error) {
	scanner := bufio.NewScanner(r)
	var sessions []model.Session
	var current *model.Session
	var globalDefaults model.Session

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}

		key := strings.ToLower(parts[0])
		val := strings.Join(parts[1:], " ")

		if key == "host" {
			// Save existing session if valid
			if current != nil && current.Name != "" && current.Name != "*" {
				finalizeSession(current, &globalDefaults)
				sessions = append(sessions, *current)
			}

			// If Host * -> these are global defaults
			if val == "*" {
				current = &globalDefaults
				current.Name = "*"
				continue
			}

			// New session
			current = &model.Session{
				Name:      val,
				Protocol:  model.ProtocolSSH,
				Port:      22,
				AuthType:  model.AuthTypeKey,
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}
			continue
		}

		if current == nil {
			continue
		}

		switch key {
		case "hostname":
			current.Host = val
		case "user":
			current.Username = val
		case "port":
			if p, err := strconv.Atoi(val); err == nil && p > 0 {
				current.Port = p
			}
		case "identityfile":
			current.KeyPath = val
			current.AuthType = model.AuthTypeKey
		case "proxyjump":
			current.ProxyJump = val
		case "remotecommand":
			current.InitialCommand = val
		case "stricthostkeychecking":
			current.StrictHostKeyChecking = model.NormalizeHostKeyPolicy(val)
		}
	}

	if current != nil && current.Name != "" && current.Name != "*" {
		finalizeSession(current, &globalDefaults)
		sessions = append(sessions, *current)
	}

	return sessions, scanner.Err()
}

func finalizeSession(s *model.Session, defaults *model.Session) {
	if s.Host == "" {
		s.Host = s.Name
	}
	if s.Username == "" && defaults.Username != "" {
		s.Username = defaults.Username
	}
	if s.Port == 22 && defaults.Port > 0 && defaults.Port != 22 {
		s.Port = defaults.Port
	}
	if s.KeyPath == "" && defaults.KeyPath != "" {
		s.KeyPath = defaults.KeyPath
	}
	if s.KeyPath != "" {
		s.AuthType = model.AuthTypeKey
	}
	if s.StrictHostKeyChecking == "" && defaults.StrictHostKeyChecking != "" {
		s.StrictHostKeyChecking = defaults.StrictHostKeyChecking
	}
	s.ID = s.DeterministicID()
}
