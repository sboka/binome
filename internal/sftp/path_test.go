package sftp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"runtime"
	"testing"
)

func TestClassifyWorkingDir(t *testing.T) {
	cases := []struct {
		wd   string
		want remotePathStyle
	}{
		{"/C:/Users/Madgosht", remoteStyleWin32Slash},
		{"/d:/work", remoteStyleWin32Slash},
		{"C:/Users/Madgosht", remoteStyleWin32Bare},
		{`C:\Users\Madgosht`, remoteStyleWin32Bare},
		{"/home/ubuntu", remoteStylePOSIX},
		{"/", remoteStylePOSIX},
		{"", remoteStyleUnknown},
	}
	for _, tc := range cases {
		if got := classifyWorkingDir(tc.wd); got != tc.want {
			t.Errorf("classifyWorkingDir(%q) = %v, want %v", tc.wd, got, tc.want)
		}
	}
}

func TestNormalizeRemotePathWithStyle(t *testing.T) {
	cases := []struct {
		name  string
		raw   string
		style remotePathStyle
		want  string
	}{
		{
			name:  "win32-openssh backslash drive path",
			raw:   `C:\Users\Madgosht\Downloads\strata-poly\_poly16.zip`,
			style: remoteStyleWin32Slash,
			want:  "/C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
		},
		{
			name:  "win32-openssh forward slash without leading slash",
			raw:   "C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
			style: remoteStyleWin32Slash,
			want:  "/C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
		},
		{
			name:  "win32-openssh already canonical",
			raw:   "/C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
			style: remoteStyleWin32Slash,
			want:  "/C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
		},
		{
			name:  "win32-openssh mixed slashes",
			raw:   `/C:\Users\Madgosht/Downloads\strata-poly\_poly16.zip`,
			style: remoteStyleWin32Slash,
			want:  "/C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
		},
		{
			name:  "win32-openssh drive root",
			raw:   `C:\`,
			style: remoteStyleWin32Slash,
			want:  "/C:/",
		},
		{
			name:  "win32-openssh relative backslash path",
			raw:   `Downloads\strata-poly\_poly16.zip`,
			style: remoteStyleWin32Slash,
			want:  "Downloads/strata-poly/_poly16.zip",
		},
		{
			name:  "bare windows backslash drive path",
			raw:   `C:\Users\Madgosht\Downloads\strata-poly\_poly16.zip`,
			style: remoteStyleWin32Bare,
			want:  "C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
		},
		{
			name:  "bare windows strips leading slash",
			raw:   "/C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
			style: remoteStyleWin32Bare,
			want:  "C:/Users/Madgosht/Downloads/strata-poly/_poly16.zip",
		},
		{
			name:  "bare windows drive root",
			raw:   `C:\`,
			style: remoteStyleWin32Bare,
			want:  "C:/",
		},
		{
			name:  "unknown style defaults drive path to win32-openssh leading slash",
			raw:   `D:\artifacts\build.zip`,
			style: remoteStyleUnknown,
			want:  "/D:/artifacts/build.zip",
		},
		{
			name:  "posix standard path untouched",
			raw:   "/tmp/strata/_poly16.zip",
			style: remoteStylePOSIX,
			want:  "/tmp/strata/_poly16.zip",
		},
		{
			name:  "posix literal backslash filename untouched",
			raw:   `/tmp/weird\name.txt`,
			style: remoteStylePOSIX,
			want:  `/tmp/weird\name.txt`,
		},
		{
			name:  "posix relative backslash filename untouched",
			raw:   `foo\bar.txt`,
			style: remoteStylePOSIX,
			want:  `foo\bar.txt`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeRemotePathWithStyle(tc.raw, tc.style)
			if got != tc.want {
				t.Errorf("normalizeRemotePathWithStyle(%q, %v) = %q, want %q", tc.raw, tc.style, got, tc.want)
			}
		})
	}
}

func TestIsWindowsDriveRoot(t *testing.T) {
	for _, root := range []string{"C:", `C:\`, "C:/", "/C:", "/C:/", `/d:\`} {
		if !isWindowsDriveRoot(root) {
			t.Errorf("expected isWindowsDriveRoot(%q) = true", root)
		}
	}
	for _, nonRoot := range []string{"/", ".", "/C:/Users", `C:\Users`, "/tmp"} {
		if isWindowsDriveRoot(nonRoot) {
			t.Errorf("expected isWindowsDriveRoot(%q) = false", nonRoot)
		}
	}
}

func TestService_UploadDownloadWindowsBackslashPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows drive-letter loopback SFTP server test runs on Windows")
	}
	service, tmpDir, cleanup := setupTestSFTPService(t)
	defer cleanup()

	winBackslashPath := filepath.FromSlash(tmpDir) + `\strata-poly\_poly16.zip`
	payload := []byte("PK\x03\x04windows-backslash-sftp-payload")
	wantSum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(wantSum[:])

	upRes, err := service.UploadStream(context.Background(), winBackslashPath, bytes.NewReader(payload), UploadOptions{
		CreateDirs: true,
	})
	if err != nil {
		t.Fatalf("UploadStream with Windows backslash path failed: %v", err)
	}
	if upRes.SHA256 != wantHash {
		t.Fatalf("sha256 mismatch: got %s, want %s", upRes.SHA256, wantHash)
	}

	var dlBuf bytes.Buffer
	dlRes, err := service.DownloadStream(context.Background(), winBackslashPath, &dlBuf, DownloadOptions{})
	if err != nil {
		t.Fatalf("DownloadStream with Windows backslash path failed: %v", err)
	}
	if dlRes.SHA256 != wantHash || !bytes.Equal(dlBuf.Bytes(), payload) {
		t.Fatalf("downloaded payload mismatch")
	}

	if err := service.Remove(winBackslashPath); err != nil {
		t.Fatalf("Remove with Windows backslash path failed: %v", err)
	}
}
