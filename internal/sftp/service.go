package sftp

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Streaming read cap: a single ReadFileRange call never buffers more than this.
const maxRangeBytes = 16 * 1024 * 1024

// ErrSizeLimitExceeded is returned when a streamed file exceeds the configured byte cap.
var ErrSizeLimitExceeded = errors.New("size limit exceeded")

// ErrFileExists is returned when a target file already exists and overwrite is false.
var ErrFileExists = errors.New("file already exists")

// UploadOptions configures streaming SFTP uploads.
type UploadOptions struct {
	Overwrite  bool
	Backup     bool
	CreateDirs bool
	Mode       *os.FileMode
	MaxBytes   int64
	OnProgress func(written int64)
}

// UploadResult reports metadata for a completed streaming upload.
type UploadResult struct {
	RemotePath       string `json:"remote_path"`
	BytesTransferred int64  `json:"bytes_transferred"`
	SHA256           string `json:"sha256"`
	BackupPath       string `json:"backup_path,omitempty"`
}

// DownloadOptions configures streaming SFTP downloads.
type DownloadOptions struct {
	MaxBytes   int64
	OnProgress func(written int64)
}

// DownloadResult reports metadata for a completed streaming download.
type DownloadResult struct {
	RemotePath       string `json:"remote_path"`
	BytesTransferred int64  `json:"bytes_transferred"`
	TotalBytes       int64  `json:"total_bytes"`
	SHA256           string `json:"sha256"`
}

type FileEntry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	IsDir   bool      `json:"is_dir"`
	Mode    string    `json:"mode"`
	ModTime time.Time `json:"mod_time"`
}

type Service struct {
	client    *sftp.Client
	styleOnce sync.Once
	style     remotePathStyle
}

func NewService(sshClient *ssh.Client) (*Service, error) {
	// Enable concurrent SFTP packet pipelining for both reads and writes.
	// Concurrent writes are safe here because UploadStream writes to a disposable
	// sibling temp file that is deleted on any error before atomic rename.
	client, err := sftp.NewClient(
		sshClient,
		sftp.UseConcurrentReads(true),
		sftp.UseConcurrentWrites(true),
		sftp.MaxConcurrentRequestsPerFile(64),
	)
	if err != nil {
		return nil, fmt.Errorf("sftp client creation failed: %w", err)
	}
	return &Service{client: client}, nil
}

func (s *Service) Close() error {
	if s.client != nil {
		return s.client.Close()
	}
	return nil
}

func (s *Service) Getwd() (string, error) {
	if s.client == nil {
		return "", fmt.Errorf("sftp client not connected")
	}
	return s.client.Getwd()
}

func (s *Service) RealPath(p string) (string, error) {
	if s.client == nil {
		return "", fmt.Errorf("sftp client not connected")
	}
	return s.client.RealPath(s.normalizePath(p))
}

func (s *Service) List(dirPath string) ([]FileEntry, error) {
	if dirPath == "" || dirPath == "." || dirPath == "~" {
		cwd, err := s.client.Getwd()
		if err == nil && cwd != "" {
			dirPath = cwd
		} else if real, err := s.client.RealPath("."); err == nil && real != "" {
			dirPath = real
		} else {
			dirPath = "/"
		}
	} else {
		dirPath = s.normalizePath(dirPath)
		// Canonicalize path
		if canon, err := s.client.RealPath(dirPath); err == nil && canon != "" {
			dirPath = canon
		}
	}

	files, err := s.client.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory %s: %w", dirPath, err)
	}

	entries := make([]FileEntry, 0)
	for _, f := range files {
		entries = append(entries, FileEntry{
			Name:    f.Name(),
			Path:    path.Join(dirPath, f.Name()),
			Size:    f.Size(),
			IsDir:   f.IsDir(),
			Mode:    f.Mode().String(),
			ModTime: f.ModTime(),
		})
	}
	return entries, nil
}

func (s *Service) ReadFile(filePath string) ([]byte, error) {
	filePath = s.normalizePath(filePath)
	f, err := s.client.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// ReadFileRange streams the byte range [offset, offset+length) of a remote file and reports
// the file's total size. It reads in bounded chunks, so the full remote file is never buffered.
// truncated is true when more bytes exist beyond the returned slice (length or the 16 MiB cap
// stopped the read). totalSize is -1 when the size could not be determined.
func (s *Service) ReadFileRange(filePath string, offset, length int64) ([]byte, int64, bool, error) {
	filePath = s.normalizePath(filePath)
	f, err := s.client.Open(filePath)
	if err != nil {
		return nil, -1, false, err
	}
	defer f.Close()

	totalSize := int64(-1)
	if fi, serr := f.Stat(); serr == nil {
		totalSize = fi.Size()
	}

	if offset > 0 {
		if _, serr := f.Seek(offset, io.SeekStart); serr != nil {
			if _, cerr := io.CopyN(io.Discard, f, offset); cerr != nil && cerr != io.EOF {
				return nil, totalSize, false, cerr
			}
		}
	}

	readLimit := length
	if readLimit <= 0 || readLimit > maxRangeBytes {
		readLimit = maxRangeBytes
	}

	data := make([]byte, 0, 32*1024)
	buf := make([]byte, 32*1024)
	remaining := readLimit
	for remaining > 0 {
		n := len(buf)
		if int64(n) > remaining {
			n = int(remaining)
		}
		got, rerr := f.Read(buf[:n])
		if got <= 0 {
			if rerr != nil && rerr != io.EOF {
				return data, totalSize, false, rerr
			}
			break
		}
		data = append(data, buf[:got]...)
		remaining -= int64(got)
	}

	truncated := false
	if totalSize >= 0 {
		truncated = offset+int64(len(data)) < totalSize
	} else if remaining == 0 {
		if more, _ := f.Read(buf); more > 0 {
			truncated = true
		}
	}
	return data, totalSize, truncated, nil
}

func (s *Service) WriteFile(filePath string, data []byte) error {
	filePath = s.normalizePath(filePath)
	f, err := s.client.Create(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

func (s *Service) Upload(remotePath string, r io.Reader) error {
	remotePath = s.normalizePath(remotePath)
	f, err := s.client.Create(remotePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, r)
	return err
}

func (s *Service) Download(remotePath string, w io.Writer) error {
	remotePath = s.normalizePath(remotePath)
	f, err := s.client.Open(remotePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// Stat returns file metadata for a remote path.
func (s *Service) Stat(remotePath string) (os.FileInfo, error) {
	if s.client == nil {
		return nil, fmt.Errorf("sftp client not connected")
	}
	return s.client.Stat(s.normalizePath(remotePath))
}

func randomHexSuffix(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func describeSFTPError(op, target string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s %q cancelled: %w", op, target, err)
	}
	if errors.Is(err, ErrSizeLimitExceeded) || errors.Is(err, ErrFileExists) {
		return err
	}
	lower := strings.ToLower(err.Error())
	switch {
	case os.IsPermission(err) || strings.Contains(lower, "permission denied"):
		return fmt.Errorf("permission denied while attempting to %s %q: %w", op, target, err)
	case os.IsNotExist(err) || strings.Contains(lower, "does not exist") || strings.Contains(lower, "no such file"):
		return fmt.Errorf("missing path while attempting to %s %q: %w", op, target, err)
	case strings.Contains(lower, "no space left") || strings.Contains(lower, "disk full") || strings.Contains(lower, "enospc"):
		return fmt.Errorf("disk full while attempting to %s %q: %w", op, target, err)
	default:
		return fmt.Errorf("failed to %s %q: %w", op, target, err)
	}
}

func writeAll(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, err := w.Write(p)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		p = p[n:]
	}
	return nil
}

// TransferResult reports metadata for a completed host-to-host streaming SFTP transfer.
type TransferResult struct {
	SrcPath          string `json:"src_path"`
	DstPath          string `json:"dst_path"`
	BytesTransferred int64  `json:"bytes_transferred"`
	SHA256           string `json:"sha256"`
	BackupPath       string `json:"backup_path,omitempty"`
}

// guardedHashReader wraps r to enforce ctx cancellation, MaxBytes, on-the-fly SHA-256
// hashing, and live progress reporting while allowing pkg/sftp's File.ReadFrom to
// pipeline concurrent SFTP write packets.
type guardedHashReader struct {
	ctx        context.Context
	r          io.Reader
	hasher     io.Writer
	maxBytes   int64
	written    int64
	onProgress func(int64)
}

func (g *guardedHashReader) Read(p []byte) (int, error) {
	if err := g.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := g.r.Read(p)
	if n > 0 {
		if g.maxBytes > 0 && g.written+int64(n) > g.maxBytes {
			return 0, fmt.Errorf("%w: upload exceeded limit of %d bytes", ErrSizeLimitExceeded, g.maxBytes)
		}
		_, _ = g.hasher.Write(p[:n])
		g.written += int64(n)
		if g.onProgress != nil {
			g.onProgress(g.written)
		}
	}
	return n, err
}

// guardedHashWriter wraps w to enforce ctx cancellation, MaxBytes, on-the-fly SHA-256
// hashing, and live progress reporting while allowing pkg/sftp's File.WriteTo to
// pipeline concurrent SFTP read packets (pkg/sftp reassembles chunks in exact file order).
type guardedHashWriter struct {
	ctx        context.Context
	w          io.Writer
	hasher     io.Writer
	maxBytes   int64
	written    int64
	onProgress func(int64)
}

func (g *guardedHashWriter) Write(p []byte) (int, error) {
	if err := g.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) == 0 {
		return 0, nil
	}
	if g.maxBytes > 0 && g.written+int64(len(p)) > g.maxBytes {
		return 0, fmt.Errorf("%w: download exceeded limit of %d bytes", ErrSizeLimitExceeded, g.maxBytes)
	}
	if err := writeAll(g.w, p); err != nil {
		return 0, err
	}
	_, _ = g.hasher.Write(p)
	g.written += int64(len(p))
	if g.onProgress != nil {
		g.onProgress(g.written)
	}
	return len(p), nil
}

func (s *Service) atomicReplace(tmpPath, remotePath string, overwriteExisting bool) error {
	if err := s.client.PosixRename(tmpPath, remotePath); err == nil {
		return nil
	}
	if err := s.client.Rename(tmpPath, remotePath); err == nil {
		return nil
	} else if !overwriteExisting {
		return err
	}
	// Fallback for SFTP servers without posix-rename@openssh.com where Rename fails if target exists.
	if remErr := s.client.Remove(remotePath); remErr != nil && !os.IsNotExist(remErr) {
		return remErr
	}
	return s.client.Rename(tmpPath, remotePath)
}

// UploadStream streams binary data from r to remotePath atomically with concurrent SFTP
// packet pipelining, SHA-256 verification, optional parent directory creation, O(1) rename
// .bak backup on overwrite, octal chmod, size limit, and context cancellation.
func (s *Service) UploadStream(ctx context.Context, remotePath string, r io.Reader, opts UploadOptions) (*UploadResult, error) {
	if s.client == nil {
		return nil, fmt.Errorf("sftp client not connected")
	}
	remotePath = strings.TrimSpace(remotePath)
	if remotePath == "" {
		return nil, fmt.Errorf("remote_path is required")
	}
	remotePath = s.normalizePath(remotePath)
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, describeSFTPError("upload", remotePath, err)
	}

	existed := false
	if fi, err := s.client.Stat(remotePath); err == nil {
		if fi.IsDir() {
			return nil, fmt.Errorf("remote path %q is a directory", remotePath)
		}
		if !opts.Overwrite {
			return nil, fmt.Errorf("%w: remote file %q (set overwrite=true to replace)", ErrFileExists, remotePath)
		}
		existed = true
	} else if !os.IsNotExist(err) && !strings.Contains(strings.ToLower(err.Error()), "no such file") && !strings.Contains(strings.ToLower(err.Error()), "does not exist") {
		return nil, describeSFTPError("stat", remotePath, err)
	}

	parentDir := path.Dir(remotePath)
	if opts.CreateDirs && parentDir != "" && parentDir != "." && parentDir != "/" && !isWindowsDriveRoot(parentDir) {
		if err := s.client.MkdirAll(parentDir); err != nil {
			return nil, describeSFTPError("create parent directory", parentDir, err)
		}
	}

	baseName := path.Base(remotePath)
	tmpName := fmt.Sprintf(".%s.binome-tmp-%s", baseName, randomHexSuffix(6))
	tmpPath := tmpName
	if parentDir != "" && parentDir != "." {
		tmpPath = path.Join(parentDir, tmpName)
	}

	tmpFile, err := s.client.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return nil, describeSFTPError("create temp file", tmpPath, err)
	}

	committed := false
	tmpClosed := false
	defer func() {
		if !tmpClosed {
			_ = tmpFile.Close()
		}
		if !committed {
			_ = s.client.Remove(tmpPath)
		}
	}()

	// Abort any blocked SFTP packet promptly if ctx is cancelled.
	cancelDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = tmpFile.Close()
		case <-cancelDone:
		}
	}()

	hasher := sha256.New()
	gr := &guardedHashReader{
		ctx:        ctx,
		r:          r,
		hasher:     hasher,
		maxBytes:   opts.MaxBytes,
		onProgress: opts.OnProgress,
	}

	_, copyErr := tmpFile.ReadFrom(gr)
	close(cancelDone)
	if copyErr != nil {
		if ctx.Err() != nil {
			return nil, describeSFTPError("upload", remotePath, ctx.Err())
		}
		return nil, describeSFTPError("upload", remotePath, copyErr)
	}
	if err := ctx.Err(); err != nil {
		return nil, describeSFTPError("upload", remotePath, err)
	}

	if opts.Mode != nil {
		if err := s.client.Chmod(tmpPath, *opts.Mode); err != nil {
			return nil, describeSFTPError("chmod", remotePath, err)
		}
	}

	tmpClosed = true
	if err := tmpFile.Close(); err != nil {
		return nil, describeSFTPError("flush/close", remotePath, err)
	}

	// O(1) instant backup via metadata rename (zero network traffic even for multi-GiB files).
	backupPath := ""
	if existed && opts.Backup {
		backupPath = remotePath + ".bak"
		if err := s.atomicReplace(remotePath, backupPath, true); err != nil {
			return nil, describeSFTPError("create backup", backupPath, err)
		}
		if err := s.atomicReplace(tmpPath, remotePath, true); err != nil {
			// Best-effort rollback so the original file is preserved if commit fails.
			_ = s.atomicReplace(backupPath, remotePath, true)
			return nil, describeSFTPError("commit uploaded file", remotePath, err)
		}
	} else {
		if err := s.atomicReplace(tmpPath, remotePath, existed && opts.Overwrite); err != nil {
			return nil, describeSFTPError("commit uploaded file", remotePath, err)
		}
	}
	committed = true

	return &UploadResult{
		RemotePath:       remotePath,
		BytesTransferred: gr.written,
		SHA256:           hex.EncodeToString(hasher.Sum(nil)),
		BackupPath:       backupPath,
	}, nil
}

// DownloadStream streams a remote file via SFTP into w using concurrent packet pipelining
// while computing its SHA-256 digest, enforcing an optional size cap, and supporting cancellation.
func (s *Service) DownloadStream(ctx context.Context, remotePath string, w io.Writer, opts DownloadOptions) (*DownloadResult, error) {
	if s.client == nil {
		return nil, fmt.Errorf("sftp client not connected")
	}
	remotePath = strings.TrimSpace(remotePath)
	if remotePath == "" {
		return nil, fmt.Errorf("remote_path is required")
	}
	remotePath = s.normalizePath(remotePath)
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, describeSFTPError("download", remotePath, err)
	}

	f, err := s.client.Open(remotePath)
	if err != nil {
		return nil, describeSFTPError("open", remotePath, err)
	}
	defer f.Close()

	totalBytes := int64(-1)
	if fi, serr := f.Stat(); serr == nil {
		if fi.IsDir() {
			return nil, fmt.Errorf("remote path %q is a directory", remotePath)
		}
		totalBytes = fi.Size()
		if opts.MaxBytes > 0 && totalBytes > opts.MaxBytes {
			return nil, fmt.Errorf("%w: remote file %q is %d bytes (limit %d bytes)", ErrSizeLimitExceeded, remotePath, totalBytes, opts.MaxBytes)
		}
	}

	cancelDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = f.Close()
		case <-cancelDone:
		}
	}()

	hasher := sha256.New()
	gw := &guardedHashWriter{
		ctx:        ctx,
		w:          w,
		hasher:     hasher,
		maxBytes:   opts.MaxBytes,
		onProgress: opts.OnProgress,
	}

	_, copyErr := f.WriteTo(gw)
	close(cancelDone)
	if copyErr != nil {
		if ctx.Err() != nil {
			return nil, describeSFTPError("download", remotePath, ctx.Err())
		}
		return nil, describeSFTPError("download", remotePath, copyErr)
	}
	if err := ctx.Err(); err != nil {
		return nil, describeSFTPError("download", remotePath, err)
	}

	return &DownloadResult{
		RemotePath:       remotePath,
		BytesTransferred: gw.written,
		TotalBytes:       totalBytes,
		SHA256:           hex.EncodeToString(hasher.Sum(nil)),
	}, nil
}

// TransferStream streams a file directly from srcSvc (srcPath) to dstSvc (dstPath) through
// an in-memory pipe with zero local disk usage, concurrent SFTP pipelining on both ends,
// and end-to-end SHA-256 verification.
func TransferStream(ctx context.Context, srcSvc *Service, srcPath string, dstSvc *Service, dstPath string, opts UploadOptions) (*TransferResult, error) {
	if srcSvc == nil || dstSvc == nil {
		return nil, fmt.Errorf("source and destination SFTP services are required")
	}
	srcPath = srcSvc.normalizePath(strings.TrimSpace(srcPath))
	if ctx == nil {
		ctx = context.Background()
	}

	// Pre-flight source stat so missing source, directory, or size-limit errors fail before
	// creating any temp file on the destination host.
	fi, err := srcSvc.Stat(srcPath)
	if err != nil {
		return nil, describeSFTPError("stat source", srcPath, err)
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("source path %q is a directory", srcPath)
	}
	if opts.MaxBytes > 0 && fi.Size() > opts.MaxBytes {
		return nil, fmt.Errorf("%w: source file %q is %d bytes (limit %d bytes)", ErrSizeLimitExceeded, srcPath, fi.Size(), opts.MaxBytes)
	}

	pipeCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	pr, pw := io.Pipe()

	type dlOutcome struct {
		res *DownloadResult
		err error
	}
	dlCh := make(chan dlOutcome, 1)
	go func() {
		dlRes, dlErr := srcSvc.DownloadStream(pipeCtx, srcPath, pw, DownloadOptions{
			MaxBytes: opts.MaxBytes,
		})
		if dlErr != nil {
			_ = pw.CloseWithError(dlErr)
		} else {
			_ = pw.Close()
		}
		dlCh <- dlOutcome{res: dlRes, err: dlErr}
	}()

	upRes, upErr := dstSvc.UploadStream(pipeCtx, dstPath, pr, opts)
	if upErr != nil {
		cancel()
		_ = pr.CloseWithError(upErr)
	} else {
		_ = pr.Close()
	}

	dlOut := <-dlCh
	if upErr != nil {
		// If the source read failed first, surface the root source error cleanly.
		if dlOut.err != nil && !errors.Is(dlOut.err, context.Canceled) && !errors.Is(dlOut.err, io.ErrClosedPipe) {
			return nil, dlOut.err
		}
		return nil, upErr
	}
	if dlOut.err != nil {
		return nil, dlOut.err
	}

	if dlOut.res != nil && dlOut.res.SHA256 != upRes.SHA256 {
		return nil, fmt.Errorf("checksum mismatch during host-to-host transfer: source=%s destination=%s", dlOut.res.SHA256, upRes.SHA256)
	}

	return &TransferResult{
		SrcPath:          srcPath,
		DstPath:          upRes.RemotePath,
		BytesTransferred: upRes.BytesTransferred,
		SHA256:           upRes.SHA256,
		BackupPath:       upRes.BackupPath,
	}, nil
}

// DownloadZip streams a remote directory compressed as a .zip archive on the fly.
func (s *Service) DownloadZip(remoteDir string, w io.Writer) error {
	remoteDir = s.normalizePath(remoteDir)
	zw := zip.NewWriter(w)
	defer zw.Close()

	walker := s.client.Walk(remoteDir)
	for walker.Step() {
		if walker.Err() != nil {
			continue
		}
		item := walker.Stat()
		if item.IsDir() {
			continue
		}

		relPath := strings.TrimPrefix(walker.Path(), remoteDir)
		relPath = strings.TrimPrefix(relPath, "/")
		if relPath == "" {
			relPath = walker.Stat().Name()
		}

		header, err := zip.FileInfoHeader(item)
		if err != nil {
			continue
		}
		header.Name = relPath
		header.Method = zip.Deflate

		writer, err := zw.CreateHeader(header)
		if err != nil {
			continue
		}

		rf, err := s.client.Open(walker.Path())
		if err != nil {
			continue
		}
		_, _ = io.Copy(writer, rf)
		rf.Close()
	}
	return nil
}

func (s *Service) Remove(remotePath string) error {
	remotePath = s.normalizePath(remotePath)
	stat, err := s.client.Stat(remotePath)
	if err != nil {
		return err
	}
	if stat.IsDir() {
		return s.client.RemoveDirectory(remotePath)
	}
	return s.client.Remove(remotePath)
}

func (s *Service) Mkdir(remotePath string) error {
	return s.client.MkdirAll(s.normalizePath(remotePath))
}

func (s *Service) Rename(oldPath, newPath string) error {
	return s.client.Rename(s.normalizePath(oldPath), s.normalizePath(newPath))
}

func (s *Service) Chmod(remotePath string, mode os.FileMode) error {
	return s.client.Chmod(s.normalizePath(remotePath), mode)
}
