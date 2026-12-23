package sftp

import (
	"path"
	"strings"
)

type remotePathStyle int

const (
	remoteStyleUnknown remotePathStyle = iota
	remoteStylePOSIX                   // e.g. Getwd() == "/home/user"
	remoteStyleWin32Slash              // Win32-OpenSSH: Getwd() == "/C:/Users/Madgosht"
	remoteStyleWin32Bare               // bare Windows SFTP server: Getwd() == "C:/Users/..." or "C:\Users\..."
)

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func hasBareWindowsDrive(p string) bool {
	return len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' &&
		(len(p) == 2 || p[2] == '\\' || p[2] == '/')
}

func hasSlashWindowsDrive(p string) bool {
	return len(p) >= 3 && p[0] == '/' && isASCIIAlpha(p[1]) && p[2] == ':' &&
		(len(p) == 3 || p[3] == '\\' || p[3] == '/')
}

func isWindowsDriveRoot(p string) bool {
	trimmed := strings.TrimRight(strings.ReplaceAll(p, "\\", "/"), "/")
	if len(trimmed) == 2 && isASCIIAlpha(trimmed[0]) && trimmed[1] == ':' {
		return true
	}
	if len(trimmed) == 3 && trimmed[0] == '/' && isASCIIAlpha(trimmed[1]) && trimmed[2] == ':' {
		return true
	}
	return false
}

func classifyWorkingDir(wd string) remotePathStyle {
	wd = strings.TrimSpace(wd)
	if hasSlashWindowsDrive(wd) {
		return remoteStyleWin32Slash
	}
	if hasBareWindowsDrive(wd) {
		return remoteStyleWin32Bare
	}
	if strings.HasPrefix(wd, "/") {
		return remoteStylePOSIX
	}
	return remoteStyleUnknown
}

func (s *Service) detectRemoteStyle() remotePathStyle {
	s.styleOnce.Do(func() {
		if s.client == nil {
			s.style = remoteStyleUnknown
			return
		}
		wd, err := s.client.Getwd()
		if err != nil {
			s.style = remoteStyleUnknown
			return
		}
		s.style = classifyWorkingDir(wd)
	})
	return s.style
}

// normalizeRemotePathWithStyle converts Windows-style remote paths (e.g.
// `C:\Users\Alice\file.zip`, `C:/Users/Alice/file.zip`, `/C:\Users\Alice\file.zip`,
// or relative `Downloads\file.zip` on a Windows SFTP target) into SFTP-compatible
// forward-slash paths matching the server's path convention, while leaving pure
// POSIX paths completely untouched.
func normalizeRemotePathWithStyle(raw string, style remotePathStyle) string {
	if raw == "" {
		return raw
	}

	if hasBareWindowsDrive(raw) || hasSlashWindowsDrive(raw) {
		slashed := strings.ReplaceAll(raw, "\\", "/")
		if !strings.HasPrefix(slashed, "/") {
			slashed = "/" + slashed
		}
		cleaned := path.Clean(slashed)
		// Preserve trailing slash for bare drive root (e.g. "/C:" -> "/C:/").
		if len(cleaned) == 3 && cleaned[0] == '/' && isASCIIAlpha(cleaned[1]) && cleaned[2] == ':' {
			cleaned += "/"
		}
		if style == remoteStyleWin32Bare {
			return strings.TrimPrefix(cleaned, "/")
		}
		return cleaned
	}

	// Only convert backslashes in non-drive paths when the remote server is confirmed Windows.
	if strings.ContainsRune(raw, '\\') && (style == remoteStyleWin32Slash || style == remoteStyleWin32Bare) {
		return strings.ReplaceAll(raw, "\\", "/")
	}

	return raw
}

// normalizePath normalizes a remote SFTP path, probing the remote server style lazily
// only when the path contains a backslash or Windows drive prefix (zero overhead for
// standard POSIX paths).
func (s *Service) normalizePath(raw string) string {
	if raw == "" {
		return raw
	}
	if !strings.ContainsRune(raw, '\\') && !hasBareWindowsDrive(raw) && !hasSlashWindowsDrive(raw) {
		return raw
	}
	return normalizeRemotePathWithStyle(raw, s.detectRemoteStyle())
}
