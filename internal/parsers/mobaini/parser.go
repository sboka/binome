package mobaini

import (
	"bufio"
	"io"
	"strconv"
	"strings"
	"time"

	"binome/internal/model"
)

// Parse reads a MobaXterm.ini or .mxtsessions file and returns parsed sessions.
func Parse(r io.Reader) ([]model.Session, error) {
	scanner := bufio.NewScanner(r)
	var sessions []model.Session
	currentFolder := ""
	inBookmarksSection := false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}

		// Detect section header: [Bookmarks], [Bookmarks_1], etc.
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.ToLower(line[1 : len(line)-1])
			if strings.HasPrefix(sec, "bookmarks") {
				inBookmarksSection = true
			} else {
				inBookmarksSection = false
			}
			continue
		}

		if !inBookmarksSection {
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])

		// SubRep specifies folder hierarchy
		if strings.EqualFold(key, "SubRep") {
			currentFolder = val
			continue
		}

		// Skip non-session keys
		if strings.EqualFold(key, "ImgNum") {
			continue
		}

		// Parse session entry
		session, ok := parseMobaSession(key, val, currentFolder)
		if ok {
			sessions = append(sessions, session)
		}
	}

	return sessions, scanner.Err()
}

func parseMobaSession(name, val, folder string) (model.Session, bool) {
	// Format is typically: #<ProtoNum>#<FieldsSeparatedBy%>#<FontSection>#...
	if !strings.HasPrefix(val, "#") {
		return model.Session{}, false
	}

	sections := strings.Split(val, "#")
	if len(sections) < 3 {
		return model.Session{}, false
	}

	protoNum := sections[1]
	body := sections[2]

	var proto model.Protocol
	switch protoNum {
	case "109":
		proto = model.ProtocolSSH
	case "1":
		proto = model.ProtocolRDP
	case "2":
		proto = model.ProtocolVNC
	default:
		proto = model.ProtocolSSH
	}

	fields := strings.Split(body, "%")
	if len(fields) < 4 {
		return model.Session{}, false
	}

	host := fields[1]
	portStr := fields[2]
	user := fields[3]

	port := 22
	if p, err := strconv.Atoi(portStr); err == nil && p > 0 {
		port = p
	} else if proto == model.ProtocolRDP {
		port = 3389
	} else if proto == model.ProtocolVNC {
		port = 5900
	}

	// Key file extraction (commonly at index 14 or searched in fields)
	keyPath := ""
	for i := 4; i < len(fields); i++ {
		f := fields[i]
		if strings.Contains(f, ".ssh") || strings.Contains(f, ".ppk") || strings.Contains(f, "id_") || strings.Contains(f, "racknerd") {
			keyPath = f
			break
		}
	}

	// Normalize MobaXterm's _ProfileDir_\ to ~/.ssh/ or standard path
	if keyPath != "" {
		keyPath = strings.ReplaceAll(keyPath, `_ProfileDir_\.ssh\`, "~/.ssh/")
		keyPath = strings.ReplaceAll(keyPath, `_ProfileDir_\`, "~/.ssh/")
		keyPath = strings.ReplaceAll(keyPath, `\`, `/`)
	}

	// Folder extraction: check trailing sections e.g. #<icon>#<folder> #-1
	sessionFolder := folder
	if len(sections) >= 6 {
		trailing := strings.TrimSpace(sections[len(sections)-2])
		trailing = strings.TrimSuffix(trailing, " -1")
		if trailing != "" && trailing != "0" {
			if sessionFolder != "" && sessionFolder != trailing {
				sessionFolder = sessionFolder + "/" + trailing
			} else {
				sessionFolder = trailing
			}
		}
	} else if sessionFolder == "" && len(sections) >= 5 {
		trailing := strings.TrimSpace(sections[len(sections)-2])
		if trailing != "" && trailing != "0" {
			sessionFolder = trailing
		}
	}

	authType := model.AuthTypePassword
	if keyPath != "" {
		authType = model.AuthTypeKey
	}

	sess := model.Session{
		Name:      name,
		Folder:    sessionFolder,
		Protocol:  proto,
		Host:      host,
		Port:      port,
		Username:  user,
		AuthType:  authType,
		KeyPath:   keyPath,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	sess.ID = sess.DeterministicID()
	return sess, true
}
