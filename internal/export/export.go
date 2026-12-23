package export

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"binome/internal/model"
)

// ExportMetadata encapsulates JSON export information.
type ExportMetadata struct {
	Version    string          `json:"version"`
	ExportedAt time.Time       `json:"exported_at"`
	Count      int             `json:"count"`
	Sessions   []model.Session `json:"sessions"`
}

// sanitizeSession returns a copy of the session with sensitive credentials stripped if requested.
func sanitizeSession(s model.Session, stripKeys bool) model.Session {
	if stripKeys {
		s.Password = ""
		s.Passphrase = ""
		s.KeyContent = ""
	}
	return s
}

// FilterSessions filters a session slice by folder prefix (or returns all if folder is empty).
func FilterSessions(sessions []model.Session, folder string) []model.Session {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return sessions
	}

	var filtered []model.Session
	for _, s := range sessions {
		if s.Folder == folder || strings.HasPrefix(s.Folder, folder+"/") {
			filtered = append(filtered, s)
		}
	}
	return filtered
}

// SSHConfig exports a slice of sessions into OpenSSH ~/.ssh/config syntax.
func SSHConfig(sessions []model.Session, stripKeys bool) string {
	var sb strings.Builder

	sb.WriteString("# ====================================================================\n")
	sb.WriteString(fmt.Sprintf("# Exported from Binôme Native on %s\n", time.Now().UTC().Format("2006-01-02 15:04:05 UTC")))
	sb.WriteString(fmt.Sprintf("# Total Sessions: %d\n", len(sessions)))
	sb.WriteString("# ====================================================================\n\n")

	// Sort sessions by folder then name for clean organization
	sorted := make([]model.Session, len(sessions))
	copy(sorted, sessions)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Folder != sorted[j].Folder {
			return sorted[i].Folder < sorted[j].Folder
		}
		return sorted[i].Name < sorted[j].Name
	})

	currentFolder := ""
	for _, s := range sorted {
		if s.Protocol != "" && s.Protocol != model.ProtocolSSH {
			// Skip non-SSH sessions (RDP/VNC) in SSH config
			continue
		}

		clean := sanitizeSession(s, stripKeys)

		if clean.Folder != currentFolder {
			currentFolder = clean.Folder
			if currentFolder != "" {
				sb.WriteString(fmt.Sprintf("# Folder: %s\n", currentFolder))
			} else {
				sb.WriteString("# Root Sessions\n")
			}
		}

		alias := clean.Name
		if alias == "" {
			alias = clean.Host
		}

		sb.WriteString(fmt.Sprintf("Host %s\n", alias))
		if clean.Host != "" && clean.Host != alias {
			sb.WriteString(fmt.Sprintf("    HostName %s\n", clean.Host))
		}
		if clean.Username != "" {
			sb.WriteString(fmt.Sprintf("    User %s\n", clean.Username))
		}
		if clean.Port > 0 && clean.Port != 22 {
			sb.WriteString(fmt.Sprintf("    Port %d\n", clean.Port))
		}
		if !stripKeys && clean.KeyPath != "" {
			sb.WriteString(fmt.Sprintf("    IdentityFile %s\n", clean.KeyPath))
		}
		if clean.ProxyJump != "" {
			sb.WriteString(fmt.Sprintf("    ProxyJump %s\n", clean.ProxyJump))
		}
		if clean.InitialCommand != "" {
			sb.WriteString(fmt.Sprintf("    RemoteCommand %s\n", clean.InitialCommand))
		}
		if clean.StrictHostKeyChecking != "" {
			sb.WriteString(fmt.Sprintf("    StrictHostKeyChecking %s\n", clean.StrictHostKeyChecking))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

// MobaIni exports sessions into desktop MobaXterm (.mxtsessions / .ini) bookmark syntax.
func MobaIni(sessions []model.Session, stripKeys bool) string {
	var sb strings.Builder

	sb.WriteString("[Bookmarks]\n")
	sb.WriteString("SubRep=\n")
	sb.WriteString("ImgNum=41\n")

	// Group sessions by folder
	folderGroups := make(map[string][]model.Session)
	var folders []string

	for _, s := range sessions {
		folder := s.Folder
		if _, exists := folderGroups[folder]; !exists {
			folders = append(folders, folder)
		}
		folderGroups[folder] = append(folderGroups[folder], s)
	}

	sort.Strings(folders)

	for _, folder := range folders {
		group := folderGroups[folder]
		if folder != "" {
			// Replace forward slashes with Windows backslashes for desktop MobaXterm
			winFolder := strings.ReplaceAll(folder, "/", "\\")
			sb.WriteString(fmt.Sprintf("\nSubRep=%s\n", winFolder))
			sb.WriteString("ImgNum=41\n")
		}

		for _, s := range group {
			clean := sanitizeSession(s, stripKeys)
			alias := clean.Name
			if alias == "" {
				alias = clean.Host
			}

			protoNum := "109" // SSH
			port := clean.Port
			if clean.Protocol == model.ProtocolRDP {
				protoNum = "1"
				if port <= 0 {
					port = 3389
				}
			} else if clean.Protocol == model.ProtocolVNC {
				protoNum = "2"
				if port <= 0 {
					port = 5900
				}
			} else if port <= 0 {
				port = 22
			}

			keyPath := ""
			if !stripKeys && clean.KeyPath != "" {
				keyPath = clean.KeyPath
			}

			// MobaXterm bookmark format: #<protoNum>#0%host%port%user%...%keyPath...#MobaFont...
			val := fmt.Sprintf("#%s#0%%%s%%%d%%%s%%%%-1%%-1%%%%%%%d%%%%0%%0%%0%%%%-1%%0%%0%%0%%%%1080%%%%0%%0%%1%%%s#MobaFont%%10%%0%%0%%-1%%15%%236,247,249%%0%%0%%0%%18%%-1%%0%%0%%0%%",
				protoNum,
				clean.Host,
				port,
				clean.Username,
				port,
				keyPath,
			)

			sb.WriteString(fmt.Sprintf("%s=%s\n", alias, val))
		}
	}

	return sb.String()
}

// JSONBackup exports sessions as an indented JSON payload with metadata.
func JSONBackup(sessions []model.Session, stripKeys bool) ([]byte, error) {
	cleaned := make([]model.Session, len(sessions))
	for i, s := range sessions {
		cleaned[i] = sanitizeSession(s, stripKeys)
	}

	meta := ExportMetadata{
		Version:    "1.0",
		ExportedAt: time.Now().UTC(),
		Count:      len(cleaned),
		Sessions:   cleaned,
	}

	return json.MarshalIndent(meta, "", "  ")
}
