package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"binome/internal/model"
	sftp_pkg "binome/internal/sftp"
	"github.com/google/uuid"
)

// maxBase64TransferBytes caps inline base64 payloads so LLM context windows stay bounded.
const maxBase64TransferBytes = 16 * 1024 * 1024

var transferHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	},
}

type uploadRequest struct {
	hostOrID      string
	remotePath    string
	contentBase64 string
	sourceURL     string
	mode          *os.FileMode
	modeStr       string
	overwrite     bool
	backup        bool
	createDirs    bool
	maxBytes      int64
}

type downloadRequest struct {
	hostOrID   string
	remotePath string
	maxBytes   int64
}

type hostTransferRequest struct {
	srcHost    string
	srcPath    string
	dstHost    string
	dstPath    string
	mode       *os.FileMode
	modeStr    string
	overwrite  bool
	backup     bool
	createDirs bool
	maxBytes   int64
}

func int64Arg(args map[string]interface{}, key string, def int64) int64 {
	val, ok := args[key]
	if !ok || val == nil {
		return def
	}
	switch v := val.(type) {
	case float64:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case string:
		if parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return parsed
		}
	}
	return def
}

func parseOctalMode(modeStr string) (*os.FileMode, error) {
	trimmed := strings.TrimSpace(modeStr)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseUint(trimmed, 8, 32)
	if err != nil || parsed > 0o7777 {
		return nil, fmt.Errorf("invalid octal mode %q (expected e.g. '0644' or '0755')", modeStr)
	}
	m := os.FileMode(parsed)
	return &m, nil
}

func (s *Server) parseUploadRequest(args map[string]interface{}) (*uploadRequest, error) {
	hostOrID := firstStringArg(args, "host_or_id", "host")
	remotePath := firstStringArg(args, "remote_path", "path")
	contentBase64, _ := args["content_base64"].(string)
	sourceURL := firstStringArg(args, "source_url", "url")
	modeStr, _ := args["mode"].(string)

	hostOrID = strings.TrimSpace(hostOrID)
	remotePath = strings.TrimSpace(remotePath)
	contentBase64 = strings.TrimSpace(contentBase64)
	sourceURL = strings.TrimSpace(sourceURL)
	modeStr = strings.TrimSpace(modeStr)

	if hostOrID == "" {
		return nil, fmt.Errorf("host_or_id is required")
	}
	if remotePath == "" {
		return nil, fmt.Errorf("remote_path is required")
	}

	if contentBase64 == "" && sourceURL == "" {
		return nil, fmt.Errorf("one of source_url or content_base64 is required (for direct workstation multi-GB uploads use POST /api/ssh/sftp/upload)")
	}
	if contentBase64 != "" && sourceURL != "" {
		return nil, fmt.Errorf("specify only one of source_url or content_base64")
	}

	mode, err := parseOctalMode(modeStr)
	if err != nil {
		return nil, err
	}

	if sourceURL != "" {
		u, uErr := url.Parse(sourceURL)
		if uErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("invalid source_url %q: must be a valid http or https URL", sourceURL)
		}
	}

	maxBytes := s.guardrails.EffectiveMaxTransferBytes(int64Arg(args, "max_bytes", 0))

	return &uploadRequest{
		hostOrID:      hostOrID,
		remotePath:    remotePath,
		contentBase64: contentBase64,
		sourceURL:     sourceURL,
		mode:          mode,
		modeStr:       modeStr,
		overwrite:     boolArg(args, "overwrite", false),
		backup:        boolArg(args, "backup", true),
		createDirs:    boolArg(args, "create_dirs", true),
		maxBytes:      maxBytes,
	}, nil
}

func (s *Server) parseDownloadRequest(args map[string]interface{}) (*downloadRequest, error) {
	hostOrID := firstStringArg(args, "host_or_id", "host")
	remotePath := firstStringArg(args, "remote_path", "path")

	hostOrID = strings.TrimSpace(hostOrID)
	remotePath = strings.TrimSpace(remotePath)

	if hostOrID == "" {
		return nil, fmt.Errorf("host_or_id is required")
	}
	if remotePath == "" {
		return nil, fmt.Errorf("remote_path is required")
	}

	maxBytes := s.guardrails.EffectiveMaxTransferBytes(int64Arg(args, "max_bytes", 0))
	if maxBytes <= 0 || maxBytes > maxBase64TransferBytes {
		maxBytes = maxBase64TransferBytes
	}

	return &downloadRequest{
		hostOrID:   hostOrID,
		remotePath: remotePath,
		maxBytes:   maxBytes,
	}, nil
}

func (s *Server) parseHostTransferRequest(args map[string]interface{}) (*hostTransferRequest, error) {
	srcHost := firstStringArg(args, "src_host", "source_host")
	srcPath := firstStringArg(args, "src_path", "source_path")
	dstHost := firstStringArg(args, "dst_host", "dest_host", "destination_host")
	dstPath := firstStringArg(args, "dst_path", "dest_path", "destination_path")
	modeStr, _ := args["mode"].(string)

	srcHost = strings.TrimSpace(srcHost)
	srcPath = strings.TrimSpace(srcPath)
	dstHost = strings.TrimSpace(dstHost)
	dstPath = strings.TrimSpace(dstPath)
	modeStr = strings.TrimSpace(modeStr)

	if srcHost == "" || srcPath == "" {
		return nil, fmt.Errorf("src_host and src_path are required")
	}
	if dstHost == "" || dstPath == "" {
		return nil, fmt.Errorf("dst_host and dst_path are required")
	}

	mode, err := parseOctalMode(modeStr)
	if err != nil {
		return nil, err
	}

	maxBytes := s.guardrails.EffectiveMaxTransferBytes(int64Arg(args, "max_bytes", 0))

	return &hostTransferRequest{
		srcHost:    srcHost,
		srcPath:    srcPath,
		dstHost:    dstHost,
		dstPath:    dstPath,
		mode:       mode,
		modeStr:    modeStr,
		overwrite:  boolArg(args, "overwrite", false),
		backup:     boolArg(args, "backup", true),
		createDirs: boolArg(args, "create_dirs", true),
		maxBytes:   maxBytes,
	}, nil
}

func decodeBase64Payload(encoded string, maxBytes int64) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, encoded)

	capBytes := int64(maxBase64TransferBytes)
	if maxBytes > 0 && maxBytes < capBytes {
		capBytes = maxBytes
	}
	if int64(base64.StdEncoding.DecodedLen(len(cleaned))) > capBytes+3 {
		return nil, fmt.Errorf("%w: content_base64 exceeds limit of %d bytes", sftp_pkg.ErrSizeLimitExceeded, capBytes)
	}

	data, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("invalid content_base64: %w", err)
	}
	if int64(len(data)) > capBytes {
		return nil, fmt.Errorf("%w: content_base64 decoded to %d bytes (limit %d bytes)", sftp_pkg.ErrSizeLimitExceeded, len(data), capBytes)
	}
	return data, nil
}

func (s *Server) openUploadSource(ctx context.Context, req *uploadRequest) (io.Reader, func() error, string, int64, error) {
	switch {
	case req.contentBase64 != "":
		data, err := decodeBase64Payload(req.contentBase64, req.maxBytes)
		if err != nil {
			return nil, nil, "content_base64", -1, err
		}
		return bytes.NewReader(data), func() error { return nil }, "content_base64", int64(len(data)), nil

	case req.sourceURL != "":
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.sourceURL, nil)
		if err != nil {
			return nil, nil, req.sourceURL, -1, fmt.Errorf("failed to build HTTP request for source_url: %w", err)
		}
		if httpReq.URL == nil || (httpReq.URL.Scheme != "http" && httpReq.URL.Scheme != "https") {
			return nil, nil, req.sourceURL, -1, fmt.Errorf("unsupported source_url scheme %q: only http and https are allowed", httpReq.URL.Scheme)
		}
		resp, err := transferHTTPClient.Do(httpReq)
		if err != nil {
			return nil, nil, req.sourceURL, -1, fmt.Errorf("failed to fetch source_url %q: %w", req.sourceURL, err)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			return nil, nil, req.sourceURL, -1, fmt.Errorf("source_url %q returned HTTP %d %s", req.sourceURL, resp.StatusCode, resp.Status)
		}
		if req.maxBytes > 0 && resp.ContentLength > req.maxBytes {
			_ = resp.Body.Close()
			return nil, nil, req.sourceURL, resp.ContentLength, fmt.Errorf("%w: source_url content-length is %d bytes (limit %d bytes)", sftp_pkg.ErrSizeLimitExceeded, resp.ContentLength, req.maxBytes)
		}
		return resp.Body, resp.Body.Close, req.sourceURL, resp.ContentLength, nil

	default:
		return nil, nil, "", -1, fmt.Errorf("no upload source specified")
	}
}

// toolUploadFile handles synchronous ssh_upload_file calls (source_url or content_base64).
func (s *Server) toolUploadFile(ctx context.Context, args map[string]interface{}) (interface{}, string, string, string, error) {
	if err := s.guardrails.ValidateWrite("ssh_upload_file"); err != nil {
		return nil, "", "", "upload file", err
	}
	req, err := s.parseUploadRequest(args)
	if err != nil {
		return nil, "", "", "upload file", err
	}

	sess, err := s.store.ResolveSession(req.hostOrID)
	if err != nil {
		return nil, "", req.hostOrID, "upload " + req.remotePath, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	start := time.Now()
	reader, closeSrc, srcLabel, _, err := s.openUploadSource(ctx, req)
	if err != nil {
		return nil, sess.ID, target, fmt.Sprintf("upload %s -> %s", srcLabel, req.remotePath), err
	}
	defer closeSrc()

	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, fmt.Sprintf("upload %s -> %s", srcLabel, req.remotePath), err
	}
	sftpSvc, err := sftp_pkg.NewService(client)
	if err != nil {
		return nil, sess.ID, target, fmt.Sprintf("upload %s -> %s", srcLabel, req.remotePath), err
	}
	defer sftpSvc.Close()

	upRes, err := sftpSvc.UploadStream(ctx, req.remotePath, reader, sftp_pkg.UploadOptions{
		Overwrite:  req.overwrite,
		Backup:     req.backup,
		CreateDirs: req.createDirs,
		Mode:       req.mode,
		MaxBytes:   req.maxBytes,
	})
	if err != nil {
		return nil, sess.ID, target, fmt.Sprintf("upload %s -> %s", srcLabel, req.remotePath), err
	}

	durationMs := time.Since(start).Milliseconds()
	out := map[string]interface{}{
		"success":           true,
		"remote_path":       upRes.RemotePath,
		"source":            srcLabel,
		"bytes_transferred": upRes.BytesTransferred,
		"sha256":            upRes.SHA256,
		"duration_ms":       durationMs,
	}
	if upRes.BackupPath != "" {
		out["backup_path"] = upRes.BackupPath
	}
	if req.modeStr != "" {
		out["mode"] = req.modeStr
	}

	summary := fmt.Sprintf("upload %s -> %s (%d bytes)", srcLabel, req.remotePath, upRes.BytesTransferred)
	return out, sess.ID, target, summary, nil
}

// toolDownloadFile handles synchronous binary-safe ssh_download_file calls (base64 inline up to 16 MiB).
func (s *Server) toolDownloadFile(ctx context.Context, args map[string]interface{}) (interface{}, string, string, string, error) {
	req, err := s.parseDownloadRequest(args)
	if err != nil {
		return nil, "", "", "download file", err
	}

	sess, err := s.store.ResolveSession(req.hostOrID)
	if err != nil {
		return nil, "", req.hostOrID, "download " + req.remotePath, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	start := time.Now()
	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, "download " + req.remotePath, err
	}
	sftpSvc, err := sftp_pkg.NewService(client)
	if err != nil {
		return nil, sess.ID, target, "download " + req.remotePath, err
	}
	defer sftpSvc.Close()

	var buf bytes.Buffer
	dlRes, err := sftpSvc.DownloadStream(ctx, req.remotePath, &buf, sftp_pkg.DownloadOptions{
		MaxBytes: req.maxBytes,
	})
	if err != nil {
		return nil, sess.ID, target, fmt.Sprintf("download %s", req.remotePath), err
	}

	durationMs := time.Since(start).Milliseconds()
	out := map[string]interface{}{
		"success":           true,
		"remote_path":       dlRes.RemotePath,
		"bytes_transferred": dlRes.BytesTransferred,
		"sha256":            dlRes.SHA256,
		"content_base64":    base64.StdEncoding.EncodeToString(buf.Bytes()),
		"duration_ms":       durationMs,
	}
	summary := fmt.Sprintf("download %s (%d bytes)", req.remotePath, dlRes.BytesTransferred)
	return out, sess.ID, target, summary, nil
}

// toolUploadFileAsync launches an asynchronous zero-disk streaming SFTP upload (source_url or content_base64).
func (s *Server) toolUploadFileAsync(args map[string]interface{}) (interface{}, string, string, string, error) {
	if err := s.guardrails.ValidateWrite("ssh_upload_file_async"); err != nil {
		return nil, "", "", "async upload file", err
	}
	req, err := s.parseUploadRequest(args)
	if err != nil {
		return nil, "", "", "async upload file", err
	}

	sess, err := s.store.ResolveSession(req.hostOrID)
	if err != nil {
		return nil, "", req.hostOrID, "async-upload " + req.remotePath, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	var (
		preOpenedReader io.Reader
		preOpenedClose  func() error
		srcLabel        string
		totalBytes      int64 = -1
	)
	switch {
	case req.contentBase64 != "":
		preOpenedReader, preOpenedClose, srcLabel, totalBytes, err = s.openUploadSource(context.Background(), req)
		if err != nil {
			return nil, sess.ID, target, fmt.Sprintf("async-upload content_base64 -> %s", req.remotePath), err
		}
	case req.sourceURL != "":
		srcLabel = req.sourceURL
	}

	taskID := uuid.New().String()
	taskCtx, cancel := context.WithCancel(context.Background())
	now := time.Now()

	task := &AsyncTask{
		ID:          taskID,
		Kind:        "upload",
		SessionID:   sess.ID,
		Host:        target,
		Command:     fmt.Sprintf("upload %s -> %s", srcLabel, req.remotePath),
		Status:      "running",
		Source:      srcLabel,
		Destination: req.remotePath,
		TotalBytes:  totalBytes,
		Mode:        req.modeStr,
		StartedAt:   now.UTC().Format(time.RFC3339),
		startedTime: now,
		cancel:      cancel,
		seq:         s.nextTaskSeq(),
	}

	s.tasksMu.Lock()
	s.tasks[taskID] = task
	s.pruneTasks()
	s.tasksMu.Unlock()

	sessCopy := *sess
	go func() {
		defer cancel()
		reader := preOpenedReader
		closeSrc := preOpenedClose
		if reader == nil {
			var openErr error
			var fetchedTotal int64
			reader, closeSrc, _, fetchedTotal, openErr = s.openUploadSource(taskCtx, req)
			if openErr != nil {
				s.finishTransferTask(task, nil, "", openErr)
				return
			}
			if fetchedTotal >= 0 {
				s.tasksMu.Lock()
				task.TotalBytes = fetchedTotal
				s.tasksMu.Unlock()
			}
		}
		if closeSrc != nil {
			defer closeSrc()
		}

		client, err := s.pool.GetClient(&sessCopy)
		if err != nil {
			s.finishTransferTask(task, nil, "", err)
			return
		}
		sftpSvc, err := sftp_pkg.NewService(client)
		if err != nil {
			s.finishTransferTask(task, nil, "", err)
			return
		}
		defer sftpSvc.Close()

		upRes, err := sftpSvc.UploadStream(taskCtx, req.remotePath, reader, sftp_pkg.UploadOptions{
			Overwrite:  req.overwrite,
			Backup:     req.backup,
			CreateDirs: req.createDirs,
			Mode:       req.mode,
			MaxBytes:   req.maxBytes,
			OnProgress: func(written int64) {
				task.bytesTransferred.Store(written)
			},
		})
		if err != nil {
			s.finishTransferTask(task, nil, "", err)
			return
		}
		s.finishTransferTask(task, &upRes.BytesTransferred, upRes.SHA256, nil, upRes.BackupPath)
	}()

	summary := fmt.Sprintf("async-upload %s -> %s (task=%s)", srcLabel, req.remotePath, taskID[:8])
	return map[string]interface{}{
		"task_id":     taskID,
		"kind":        "upload",
		"status":      "running",
		"host":        target,
		"source":      srcLabel,
		"destination": req.remotePath,
		"total_bytes": totalBytes,
		"hint":        "Poll ssh_get_task(task_id) for progress and SHA-256 on completion; ssh_cancel_task aborts the transfer.",
	}, sess.ID, target, summary, nil
}

// toolTransferFile streams a file directly between two managed SSH hosts over SFTP with
// zero disk usage on Binôme, concurrent pipelining on both ends, and end-to-end SHA-256 verification.
func (s *Server) toolTransferFile(ctx context.Context, args map[string]interface{}) (interface{}, string, string, string, error) {
	if err := s.guardrails.ValidateWrite("ssh_transfer_file"); err != nil {
		return nil, "", "", "transfer file", err
	}
	if p := model.PrincipalFrom(ctx); !p.CanAny(model.ScopeMCPRead, model.ScopeMCPWrite, model.ScopeSFTPRead) {
		return nil, "", "", "insufficient token scope", fmt.Errorf("permission denied: token lacks read scope (%s, %s, or %s) to read source host", model.ScopeMCPRead, model.ScopeMCPWrite, model.ScopeSFTPRead)
	}

	req, err := s.parseHostTransferRequest(args)
	if err != nil {
		return nil, "", "", "transfer file", err
	}

	srcSess, err := s.store.ResolveSession(req.srcHost)
	if err != nil {
		return nil, "", req.srcHost, "transfer " + req.srcPath, fmt.Errorf("source host: %w", err)
	}
	dstSess, err := s.store.ResolveSession(req.dstHost)
	if err != nil {
		return nil, "", req.dstHost, "transfer " + req.dstPath, fmt.Errorf("destination host: %w", err)
	}

	srcLabel := fmt.Sprintf("%s:%s", srcSess.Name, req.srcPath)
	dstLabel := fmt.Sprintf("%s:%s", dstSess.Name, req.dstPath)
	target := fmt.Sprintf("%s -> %s", srcSess.Name, dstSess.Name)

	start := time.Now()
	srcClient, err := s.pool.GetClient(srcSess)
	if err != nil {
		return nil, dstSess.ID, target, fmt.Sprintf("transfer %s -> %s", srcLabel, dstLabel), fmt.Errorf("source host connect: %w", err)
	}
	dstClient, err := s.pool.GetClient(dstSess)
	if err != nil {
		return nil, dstSess.ID, target, fmt.Sprintf("transfer %s -> %s", srcLabel, dstLabel), fmt.Errorf("destination host connect: %w", err)
	}

	srcSvc, err := sftp_pkg.NewService(srcClient)
	if err != nil {
		return nil, dstSess.ID, target, fmt.Sprintf("transfer %s -> %s", srcLabel, dstLabel), fmt.Errorf("source sftp: %w", err)
	}
	defer srcSvc.Close()

	dstSvc, err := sftp_pkg.NewService(dstClient)
	if err != nil {
		return nil, dstSess.ID, target, fmt.Sprintf("transfer %s -> %s", srcLabel, dstLabel), fmt.Errorf("destination sftp: %w", err)
	}
	defer dstSvc.Close()

	txRes, err := sftp_pkg.TransferStream(ctx, srcSvc, req.srcPath, dstSvc, req.dstPath, sftp_pkg.UploadOptions{
		Overwrite:  req.overwrite,
		Backup:     req.backup,
		CreateDirs: req.createDirs,
		Mode:       req.mode,
		MaxBytes:   req.maxBytes,
	})
	if err != nil {
		return nil, dstSess.ID, target, fmt.Sprintf("transfer %s -> %s", srcLabel, dstLabel), err
	}

	durationMs := time.Since(start).Milliseconds()
	out := map[string]interface{}{
		"success":           true,
		"src_host":          fmt.Sprintf("%s (%s:%d)", srcSess.Name, srcSess.Host, srcSess.Port),
		"src_path":          txRes.SrcPath,
		"dst_host":          fmt.Sprintf("%s (%s:%d)", dstSess.Name, dstSess.Host, dstSess.Port),
		"dst_path":          txRes.DstPath,
		"bytes_transferred": txRes.BytesTransferred,
		"sha256":            txRes.SHA256,
		"duration_ms":       durationMs,
	}
	if txRes.BackupPath != "" {
		out["backup_path"] = txRes.BackupPath
	}
	if req.modeStr != "" {
		out["mode"] = req.modeStr
	}

	summary := fmt.Sprintf("transfer %s -> %s (%d bytes)", srcLabel, dstLabel, txRes.BytesTransferred)
	return out, dstSess.ID, target, summary, nil
}

// toolTransferFileAsync launches an asynchronous zero-disk host-to-host SFTP stream tracked in the task registry.
func (s *Server) toolTransferFileAsync(ctx context.Context, args map[string]interface{}) (interface{}, string, string, string, error) {
	if err := s.guardrails.ValidateWrite("ssh_transfer_file_async"); err != nil {
		return nil, "", "", "async transfer file", err
	}
	if p := model.PrincipalFrom(ctx); !p.CanAny(model.ScopeMCPRead, model.ScopeMCPWrite, model.ScopeSFTPRead) {
		return nil, "", "", "insufficient token scope", fmt.Errorf("permission denied: token lacks read scope (%s, %s, or %s) to read source host", model.ScopeMCPRead, model.ScopeMCPWrite, model.ScopeSFTPRead)
	}

	req, err := s.parseHostTransferRequest(args)
	if err != nil {
		return nil, "", "", "async transfer file", err
	}

	srcSess, err := s.store.ResolveSession(req.srcHost)
	if err != nil {
		return nil, "", req.srcHost, "async-transfer " + req.srcPath, fmt.Errorf("source host: %w", err)
	}
	dstSess, err := s.store.ResolveSession(req.dstHost)
	if err != nil {
		return nil, "", req.dstHost, "async-transfer " + req.dstPath, fmt.Errorf("destination host: %w", err)
	}

	srcLabel := fmt.Sprintf("%s:%s", srcSess.Name, req.srcPath)
	dstLabel := fmt.Sprintf("%s:%s", dstSess.Name, req.dstPath)
	target := fmt.Sprintf("%s -> %s", srcSess.Name, dstSess.Name)

	taskID := uuid.New().String()
	taskCtx, cancel := context.WithCancel(context.Background())
	now := time.Now()

	task := &AsyncTask{
		ID:          taskID,
		Kind:        "transfer",
		SessionID:   dstSess.ID,
		Host:        target,
		Command:     fmt.Sprintf("transfer %s -> %s", srcLabel, dstLabel),
		Status:      "running",
		Source:      srcLabel,
		Destination: dstLabel,
		TotalBytes:  -1,
		Mode:        req.modeStr,
		StartedAt:   now.UTC().Format(time.RFC3339),
		startedTime: now,
		cancel:      cancel,
		seq:         s.nextTaskSeq(),
	}

	s.tasksMu.Lock()
	s.tasks[taskID] = task
	s.pruneTasks()
	s.tasksMu.Unlock()

	srcCopy := *srcSess
	dstCopy := *dstSess
	go func() {
		defer cancel()

		srcClient, err := s.pool.GetClient(&srcCopy)
		if err != nil {
			s.finishTransferTask(task, nil, "", fmt.Errorf("source host connect: %w", err))
			return
		}
		dstClient, err := s.pool.GetClient(&dstCopy)
		if err != nil {
			s.finishTransferTask(task, nil, "", fmt.Errorf("destination host connect: %w", err))
			return
		}

		srcSvc, err := sftp_pkg.NewService(srcClient)
		if err != nil {
			s.finishTransferTask(task, nil, "", fmt.Errorf("source sftp: %w", err))
			return
		}
		defer srcSvc.Close()

		dstSvc, err := sftp_pkg.NewService(dstClient)
		if err != nil {
			s.finishTransferTask(task, nil, "", fmt.Errorf("destination sftp: %w", err))
			return
		}
		defer dstSvc.Close()

		if fi, statErr := srcSvc.Stat(req.srcPath); statErr == nil && !fi.IsDir() {
			s.tasksMu.Lock()
			task.TotalBytes = fi.Size()
			s.tasksMu.Unlock()
		}

		txRes, err := sftp_pkg.TransferStream(taskCtx, srcSvc, req.srcPath, dstSvc, req.dstPath, sftp_pkg.UploadOptions{
			Overwrite:  req.overwrite,
			Backup:     req.backup,
			CreateDirs: req.createDirs,
			Mode:       req.mode,
			MaxBytes:   req.maxBytes,
			OnProgress: func(written int64) {
				task.bytesTransferred.Store(written)
			},
		})
		if err != nil {
			s.finishTransferTask(task, nil, "", err)
			return
		}
		s.finishTransferTask(task, &txRes.BytesTransferred, txRes.SHA256, nil, txRes.BackupPath)
	}()

	summary := fmt.Sprintf("async-transfer %s -> %s (task=%s)", srcLabel, dstLabel, taskID[:8])
	return map[string]interface{}{
		"task_id":     taskID,
		"kind":        "transfer",
		"status":      "running",
		"host":        target,
		"source":      srcLabel,
		"destination": dstLabel,
		"total_bytes": -1,
		"hint":        "Poll ssh_get_task(task_id) for live progress and SHA-256 on completion; ssh_cancel_task aborts the transfer.",
	}, dstSess.ID, target, summary, nil
}

func (s *Server) finishTransferTask(task *AsyncTask, finalBytes *int64, sha256Hex string, err error, backupPath ...string) {
	s.tasksMu.Lock()
	defer s.tasksMu.Unlock()

	if finalBytes != nil {
		task.bytesTransferred.Store(*finalBytes)
	}
	task.DurationMs = time.Since(task.startedTime).Milliseconds()
	task.CompletedAt = time.Now().UTC().Format(time.RFC3339)

	// Preserve explicit cancellation status set by taskCancel.
	if task.Status == "cancelled" {
		return
	}

	if err != nil {
		if errors.Is(err, context.Canceled) {
			task.Status = "cancelled"
		} else {
			task.Status = "failed"
			task.Error = err.Error()
		}
		return
	}

	task.Status = "completed"
	task.SHA256 = sha256Hex
	if len(backupPath) > 0 && backupPath[0] != "" {
		task.BackupPath = backupPath[0]
	}
}
