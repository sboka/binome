package sftp

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pkg_sftp "github.com/pkg/sftp"
)

func setupTestSFTPService(t *testing.T) (*Service, string, func()) {
	tmpDir, err := os.MkdirTemp("", "binome_sftp_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	clientConn, serverConn := net.Pipe()

	server, err := pkg_sftp.NewServer(serverConn)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		t.Fatalf("failed to create sftp server: %v", err)
	}

	go func() {
		_ = server.Serve()
	}()

	client, err := pkg_sftp.NewClientPipe(clientConn, clientConn)
	if err != nil {
		_ = server.Close()
		_ = os.RemoveAll(tmpDir)
		t.Fatalf("failed to create sftp client: %v", err)
	}

	service := &Service{client: client}

	cleanup := func() {
		_ = service.Close()
		_ = server.Close()
		_ = clientConn.Close()
		_ = serverConn.Close()
		_ = os.RemoveAll(tmpDir)
	}

	return service, filepath.ToSlash(tmpDir), cleanup
}

func TestService_ReadWriteFile(t *testing.T) {
	service, tmpDir, cleanup := setupTestSFTPService(t)
	defer cleanup()

	targetFile := tmpDir + "/test_write.txt"
	content := []byte("Hello Binôme SFTP Service!")

	// 1. Write file
	if err := service.WriteFile(targetFile, content); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	// 2. Read file
	readData, err := service.ReadFile(targetFile)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}

	if string(readData) != string(content) {
		t.Fatalf("expected '%s', got '%s'", string(content), string(readData))
	}
}

func TestService_UploadDownload(t *testing.T) {
	service, tmpDir, cleanup := setupTestSFTPService(t)
	defer cleanup()

	targetFile := tmpDir + "/stream_file.bin"
	payload := "Binary Stream Payload 1234567890"

	// 1. Upload via Reader
	if err := service.Upload(targetFile, strings.NewReader(payload)); err != nil {
		t.Fatalf("Upload failed: %v", err)
	}

	// 2. Download via Writer
	var buf bytes.Buffer
	if err := service.Download(targetFile, &buf); err != nil {
		t.Fatalf("Download failed: %v", err)
	}

	if buf.String() != payload {
		t.Fatalf("expected downloaded stream '%s', got '%s'", payload, buf.String())
	}
}

func TestService_MkdirListRemove(t *testing.T) {
	service, tmpDir, cleanup := setupTestSFTPService(t)
	defer cleanup()

	subDir := tmpDir + "/test_dir"

	// 1. Mkdir
	if err := service.Mkdir(subDir); err != nil {
		t.Fatalf("Mkdir failed: %v", err)
	}

	// 2. Write file inside dir
	file1 := subDir + "/file1.txt"
	if err := service.WriteFile(file1, []byte("Content 1")); err != nil {
		t.Fatalf("WriteFile in subdir failed: %v", err)
	}

	// 3. List
	entries, err := service.List(subDir)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}

	if len(entries) != 1 {
		t.Fatalf("expected 1 entry in subdir, got %d", len(entries))
	}
	if entries[0].Name != "file1.txt" {
		t.Errorf("expected file1.txt, got %s", entries[0].Name)
	}
	if entries[0].IsDir {
		t.Errorf("expected file1.txt to be file, not dir")
	}

	// 4. Remove file
	if err := service.Remove(file1); err != nil {
		t.Fatalf("Remove file failed: %v", err)
	}

	// 5. Remove directory
	if err := service.Remove(subDir); err != nil {
		t.Fatalf("Remove dir failed: %v", err)
	}
}

func TestService_Rename(t *testing.T) {
	service, tmpDir, cleanup := setupTestSFTPService(t)
	defer cleanup()

	oldPath := tmpDir + "/old_name.txt"
	newPath := tmpDir + "/new_name.txt"

	if err := service.WriteFile(oldPath, []byte("Rename me")); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	if err := service.Rename(oldPath, newPath); err != nil {
		t.Fatalf("Rename failed: %v", err)
	}

	// Old path should not exist
	if _, err := service.ReadFile(oldPath); err == nil {
		t.Errorf("expected old path to be gone")
	}

	// New path should have the content
	data, err := service.ReadFile(newPath)
	if err != nil {
		t.Fatalf("ReadFile on new path failed: %v", err)
	}
	if string(data) != "Rename me" {
		t.Errorf("expected 'Rename me', got '%s'", string(data))
	}
}

func TestService_DownloadZip(t *testing.T) {
	service, tmpDir, cleanup := setupTestSFTPService(t)
	defer cleanup()

	zipDir := tmpDir + "/zip_folder"
	_ = service.Mkdir(zipDir)
	_ = service.WriteFile(zipDir+"/doc1.txt", []byte("Document 1"))
	_ = service.WriteFile(zipDir+"/doc2.txt", []byte("Document 2"))

	var zipBuf bytes.Buffer
	if err := service.DownloadZip(zipDir, &zipBuf); err != nil {
		t.Fatalf("DownloadZip failed: %v", err)
	}

	// Verify zip contents
	zr, err := zip.NewReader(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()))
	if err != nil {
		t.Fatalf("failed to read zip: %v", err)
	}

	names := make(map[string]bool)
	for _, f := range zr.File {
		names[f.Name] = true
	}

	if !names["doc1.txt"] || !names["doc2.txt"] {
		t.Errorf("expected doc1.txt and doc2.txt in zip, got: %v", names)
	}
}

func TestService_GetwdAndRealPath(t *testing.T) {
	service, _, cleanup := setupTestSFTPService(t)
	defer cleanup()

	// In loopback net.pipe, RealPath(".") returns current path
	real, err := service.RealPath(".")
	if err != nil {
		t.Fatalf("RealPath failed: %v", err)
	}
	if real == "" {
		t.Errorf("expected non-empty RealPath")
	}
}

func TestService_ReadFileRange(t *testing.T) {
	service, tmpDir, cleanup := setupTestSFTPService(t)
	defer cleanup()

	p := tmpDir + "/ranged.bin"
	full := make([]byte, 5000)
	for i := range full {
		full[i] = byte(i % 251)
	}
	if err := service.WriteFile(p, full); err != nil {
		t.Fatalf("setup WriteFile failed: %v", err)
	}

	got, size, trunc, err := service.ReadFileRange(p, 1000, 3000)
	if err != nil {
		t.Fatalf("ReadFileRange failed: %v", err)
	}
	if size != 5000 {
		t.Errorf("expected total size 5000, got %d", size)
	}
	if len(got) != 3000 || !trunc {
		t.Errorf("expected 3000 bytes + truncated=true for 5000-byte file, got %d/%v", len(got), trunc)
	}

	head, _, trunc2, err2 := service.ReadFileRange(p, 0, 4096)
	if err2 != nil || len(head) != 4096 || !trunc2 {
		t.Errorf("head range wrong: %d/%v", len(head), trunc2)
	}

	tail, _, trunc3, err3 := service.ReadFileRange(p, 4000, 2000)
	if err3 != nil || len(tail) != 1000 || trunc3 {
		t.Errorf("tail range wrong: %d/%v", len(tail), trunc3)
	}
}

func TestService_NilClient(t *testing.T) {
	svc := &Service{client: nil}

	if _, err := svc.Getwd(); err == nil {
		t.Errorf("expected error on nil client Getwd()")
	}
	if _, err := svc.RealPath("."); err == nil {
		t.Errorf("expected error on nil client RealPath()")
	}
	if err := svc.Close(); err != nil {
		t.Errorf("expected nil error on nil client Close()")
	}
}

func TestService_UploadDownloadStream(t *testing.T) {
	service, tmpDir, cleanup := setupTestSFTPService(t)
	defer cleanup()

	// Binary payload (> 64 KiB chunk size) with NUL and non-UTF8 bytes.
	payload := make([]byte, 150*1024+13)
	for i := range payload {
		payload[i] = byte(i % 256)
	}
	wantSum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(wantSum[:])

	remotePath := tmpDir + "/nested/dir/blob.bin"
	mode := os.FileMode(0o644)

	// 1. Initial upload with create_dirs=true and mode
	var lastProgress int64
	upRes, err := service.UploadStream(context.Background(), remotePath, bytes.NewReader(payload), UploadOptions{
		Overwrite:  false,
		Backup:     true,
		CreateDirs: true,
		Mode:       &mode,
		OnProgress: func(n int64) { lastProgress = n },
	})
	if err != nil {
		t.Fatalf("UploadStream failed: %v", err)
	}
	if upRes.BytesTransferred != int64(len(payload)) || lastProgress != int64(len(payload)) {
		t.Fatalf("unexpected bytes transferred: %d (progress %d), want %d", upRes.BytesTransferred, lastProgress, len(payload))
	}
	if upRes.SHA256 != wantHash {
		t.Fatalf("upload sha256 mismatch: got %s, want %s", upRes.SHA256, wantHash)
	}
	if upRes.BackupPath != "" {
		t.Errorf("expected no backup on initial upload, got %q", upRes.BackupPath)
	}

	// 2. Overwrite=false should reject existing remote file
	_, err = service.UploadStream(context.Background(), remotePath, strings.NewReader("replacement"), UploadOptions{
		Overwrite: false,
	})
	if !errors.Is(err, ErrFileExists) {
		t.Fatalf("expected ErrFileExists when overwrite=false, got: %v", err)
	}

	// 3. Overwrite=true + Backup=true replaces atomically and writes original to .bak
	replacement := []byte("brand new binary \x00\xff content")
	repSum := sha256.Sum256(replacement)
	upRes2, err := service.UploadStream(context.Background(), remotePath, bytes.NewReader(replacement), UploadOptions{
		Overwrite: true,
		Backup:    true,
	})
	if err != nil {
		t.Fatalf("UploadStream overwrite failed: %v", err)
	}
	if upRes2.BackupPath != upRes2.RemotePath+".bak" {
		t.Fatalf("expected backup_path %q, got %q", upRes2.RemotePath+".bak", upRes2.BackupPath)
	}
	if upRes2.SHA256 != hex.EncodeToString(repSum[:]) {
		t.Fatalf("replacement sha256 mismatch: %s", upRes2.SHA256)
	}

	bakBytes, err := service.ReadFile(upRes2.BackupPath)
	if err != nil {
		t.Fatalf("failed reading .bak file: %v", err)
	}
	if !bytes.Equal(bakBytes, payload) {
		t.Fatalf(".bak file did not match original payload")
	}

	// 4. DownloadStream verifies bytes and SHA-256
	var dlBuf bytes.Buffer
	dlRes, err := service.DownloadStream(context.Background(), remotePath, &dlBuf, DownloadOptions{})
	if err != nil {
		t.Fatalf("DownloadStream failed: %v", err)
	}
	if dlRes.SHA256 != hex.EncodeToString(repSum[:]) || !bytes.Equal(dlBuf.Bytes(), replacement) {
		t.Fatalf("downloaded content/sha256 mismatch")
	}

	// 5. MaxBytes enforcement on upload and download
	_, err = service.UploadStream(context.Background(), tmpDir+"/too_big.bin", bytes.NewReader(payload), UploadOptions{
		MaxBytes: 1024,
	})
	if !errors.Is(err, ErrSizeLimitExceeded) {
		t.Fatalf("expected ErrSizeLimitExceeded on upload, got: %v", err)
	}
	if _, statErr := service.Stat(tmpDir + "/too_big.bin"); statErr == nil {
		t.Errorf("oversized upload should not have created target file")
	}

	var smallBuf bytes.Buffer
	_, err = service.DownloadStream(context.Background(), upRes2.BackupPath, &smallBuf, DownloadOptions{
		MaxBytes: 1024,
	})
	if !errors.Is(err, ErrSizeLimitExceeded) {
		t.Fatalf("expected ErrSizeLimitExceeded on download, got: %v", err)
	}

	// 6. Context cancellation cleans up temp file
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = service.UploadStream(ctx, tmpDir+"/cancelled.bin", io.NopCloser(bytes.NewReader(payload)), UploadOptions{})
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled error, got: %v", err)
	}
	entries, _ := service.List(tmpDir)
	for _, e := range entries {
		if strings.Contains(e.Name, ".binome-tmp-") {
			t.Errorf("leftover temp file after cancelled upload: %s", e.Name)
		}
	}
}

func TestService_TransferStreamHostToHost(t *testing.T) {
	srcSvc, srcDir, cleanSrc := setupTestSFTPService(t)
	defer cleanSrc()
	dstSvc, dstDir, cleanDst := setupTestSFTPService(t)
	defer cleanDst()

	payload := make([]byte, 512*1024+19)
	for i := range payload {
		payload[i] = byte((i*17 + 3) % 256)
	}
	wantSum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(wantSum[:])

	srcPath := srcDir + "/origin.bin"
	dstPath := dstDir + "/replicated/sub/dest.bin"
	if err := srcSvc.WriteFile(srcPath, payload); err != nil {
		t.Fatalf("seed source failed: %v", err)
	}

	mode := os.FileMode(0o644)
	txRes, err := TransferStream(context.Background(), srcSvc, srcPath, dstSvc, dstPath, UploadOptions{
		CreateDirs: true,
		Mode:       &mode,
	})
	if err != nil {
		t.Fatalf("TransferStream failed: %v", err)
	}
	if txRes.BytesTransferred != int64(len(payload)) || txRes.SHA256 != wantHash {
		t.Fatalf("unexpected TransferResult: %+v", txRes)
	}

	gotDst, err := dstSvc.ReadFile(dstPath)
	if err != nil || !bytes.Equal(gotDst, payload) {
		t.Fatalf("destination bytes mismatch (err=%v)", err)
	}

	// Overwrite=false should fail on second transfer
	_, err = TransferStream(context.Background(), srcSvc, srcPath, dstSvc, dstPath, UploadOptions{
		Overwrite: false,
	})
	if !errors.Is(err, ErrFileExists) {
		t.Fatalf("expected ErrFileExists on duplicate transfer, got: %v", err)
	}

	// Overwrite=true + Backup=true should rename existing dest to .bak in O(1)
	payload2 := []byte("second-version-\x00\xff")
	sum2 := sha256.Sum256(payload2)
	srcPath2 := srcDir + "/origin_v2.bin"
	if err := srcSvc.WriteFile(srcPath2, payload2); err != nil {
		t.Fatalf("seed v2 failed: %v", err)
	}
	txRes2, err := TransferStream(context.Background(), srcSvc, srcPath2, dstSvc, dstPath, UploadOptions{
		Overwrite: true,
		Backup:    true,
	})
	if err != nil {
		t.Fatalf("TransferStream overwrite failed: %v", err)
	}
	if txRes2.BackupPath != txRes2.DstPath+".bak" || txRes2.SHA256 != hex.EncodeToString(sum2[:]) {
		t.Fatalf("unexpected overwrite TransferResult: %+v", txRes2)
	}
	bakData, err := dstSvc.ReadFile(dstPath + ".bak")
	if err != nil || !bytes.Equal(bakData, payload) {
		t.Fatalf("O(1) backup content mismatch (err=%v)", err)
	}
}
