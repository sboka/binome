package mcp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"binome/internal/model"
	pkg_sftp "github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// startMockSSHSFTPServer starts an in-process SSH server that handles the "sftp" subsystem
// using github.com/pkg/sftp, enabling full end-to-end MCP SFTP transfer integration tests.
func startMockSSHSFTPServer(t *testing.T) (int, string, func()) {
	t.Helper()
	remoteRoot := t.TempDir()

	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatalf("failed to create signer: %v", err)
	}

	sshCfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) != "" {
				return nil, nil
			}
			return nil, fmt.Errorf("unauthorized")
		},
	}
	sshCfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}

	go func() {
		for {
			tcpConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, sshCfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel")
						continue
					}
					ch, requests, err := newChan.Accept()
					if err != nil {
						continue
					}
					go func(in <-chan *ssh.Request) {
						for req := range in {
							if req.Type == "subsystem" && len(req.Payload) >= 4 && string(req.Payload[4:]) == "sftp" {
								_ = req.Reply(true, nil)
								sftpSrv, sErr := pkg_sftp.NewServer(ch)
								if sErr != nil {
									_ = ch.Close()
									return
								}
								_ = sftpSrv.Serve()
								_ = sftpSrv.Close()
								_ = ch.Close()
								return
							}
							if req.WantReply {
								_ = req.Reply(false, nil)
							}
						}
					}(requests)
				}
			}(tcpConn)
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	return port, filepath.ToSlash(remoteRoot), func() { _ = ln.Close() }
}

func seedNamedSFTPSession(t *testing.T, srv *Server, id, name string, port int) {
	t.Helper()
	sess := &model.Session{
		ID:       id,
		Name:     name,
		Folder:   "Testing",
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     port,
		Username: "tester",
		AuthType: model.AuthTypePassword,
		Password: "secret",
	}
	if err := srv.store.SaveSession(sess); err != nil {
		t.Fatalf("failed to save SFTP session %s: %v", name, err)
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestMCPTransfer_Base64SourceURLAndBackup(t *testing.T) {
	port, remoteRoot, cleanup := startMockSSHSFTPServer(t)
	defer cleanup()

	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true})
	seedNamedSFTPSession(t, srv, "sftp-host-a", "sftp-alpha", port)

	// 1. Upload via content_base64 (with wrapped newlines) + create_dirs + mode
	binData := make([]byte, 200*1024+13)
	for i := range binData {
		binData[i] = byte((i*31 + 7) % 256)
	}
	wantHash := sha256Hex(binData)
	encoded := base64.StdEncoding.EncodeToString(binData)
	wrapped := encoded[:64] + "\n" + encoded[64:]

	remotePath := remoteRoot + "/releases/v1/inline.bin"
	upRes, err := srv.InvokeTool("http", "ssh_upload_file", map[string]interface{}{
		"host_or_id":     "sftp-alpha",
		"content_base64": wrapped,
		"remote_path":    remotePath,
		"mode":           "0644",
		"create_dirs":    true,
	})
	if err != nil {
		t.Fatalf("content_base64 upload failed: %v", err)
	}
	um := upRes.(map[string]interface{})
	if um["success"] != true || um["sha256"] != wantHash || um["bytes_transferred"] != int64(len(binData)) {
		t.Fatalf("unexpected upload response: %+v", um)
	}

	// Verify audit log captured bytes_transferred
	logs, err := store.GetAuditLogs(5)
	if err != nil || len(logs) == 0 || logs[0].ToolName != "ssh_upload_file" || logs[0].Bytes != int64(len(binData)) {
		t.Errorf("expected audit log with bytes=%d, got: %+v (err=%v)", len(binData), logs, err)
	}

	// 2. Download via ssh_download_file (returns base64 + sha256)
	dlRes, err := srv.InvokeTool("http", "ssh_download_file", map[string]interface{}{
		"host_or_id":  "sftp-alpha",
		"remote_path": remotePath,
	})
	if err != nil {
		t.Fatalf("ssh_download_file failed: %v", err)
	}
	dlm := dlRes.(map[string]interface{})
	if dlm["content_base64"] != encoded || dlm["sha256"] != wantHash {
		t.Fatalf("ssh_download_file mismatch: got sha=%v", dlm["sha256"])
	}

	// 3. Overwrite=false rejected; overwrite=true + backup=true performs O(1) .bak rename
	_, err = srv.InvokeTool("http", "ssh_upload_file", map[string]interface{}{
		"host_or_id":     "sftp-alpha",
		"content_base64": base64.StdEncoding.EncodeToString([]byte("dup")),
		"remote_path":    remotePath,
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected overwrite=false error, got: %v", err)
	}

	v2 := []byte("v2 binary \x00\x01\xfe\xff replacement")
	ovRes, err := srv.InvokeTool("http", "ssh_upload_file", map[string]interface{}{
		"host_or_id":     "sftp-alpha",
		"content_base64": base64.StdEncoding.EncodeToString(v2),
		"remote_path":    remotePath,
		"overwrite":      true,
		"backup":         true,
	})
	if err != nil {
		t.Fatalf("overwrite upload failed: %v", err)
	}
	ovm := ovRes.(map[string]interface{})
	wantBak := ovm["remote_path"].(string) + ".bak"
	if ovm["backup_path"] != wantBak || ovm["sha256"] != sha256Hex(v2) {
		t.Fatalf("unexpected overwrite response: %+v", ovm)
	}
	bakBytes, err := os.ReadFile(filepath.FromSlash(remotePath + ".bak"))
	if err != nil || !bytes.Equal(bakBytes, binData) {
		t.Fatalf(".bak file did not match original bytes (err=%v)", err)
	}

	// 4. Upload via source_url (zero-disk streaming) + 404 + invalid scheme
	httpPayload := bytes.Repeat([]byte("STREAM-URL-DATA-\x00\xff"), 8192)
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(httpPayload)
	}))
	defer httpSrv.Close()

	urlRemote := remoteRoot + "/from_url.bin"
	urlRes, err := srv.InvokeTool("http", "ssh_upload_file", map[string]interface{}{
		"host_or_id":  "sftp-alpha",
		"source_url":  httpSrv.URL + "/file.bin",
		"remote_path": urlRemote,
	})
	if err != nil {
		t.Fatalf("source_url upload failed: %v", err)
	}
	urlMap := urlRes.(map[string]interface{})
	if urlMap["sha256"] != sha256Hex(httpPayload) || urlMap["bytes_transferred"] != int64(len(httpPayload)) {
		t.Fatalf("source_url upload mismatch: %+v", urlMap)
	}

	_, err = srv.InvokeTool("http", "ssh_upload_file", map[string]interface{}{
		"host_or_id":  "sftp-alpha",
		"source_url":  httpSrv.URL + "/missing",
		"remote_path": remoteRoot + "/never.bin",
	})
	if err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("expected HTTP 404 error, got: %v", err)
	}

	_, err = srv.InvokeTool("http", "ssh_upload_file", map[string]interface{}{
		"host_or_id":  "sftp-alpha",
		"source_url":  "file:///etc/passwd",
		"remote_path": remoteRoot + "/bad.bin",
	})
	if err == nil || !strings.Contains(err.Error(), "http or https") {
		t.Fatalf("expected invalid scheme error, got: %v", err)
	}
}

func TestMCPTransfer_HostToHostSyncAndAsync(t *testing.T) {
	portA, rootA, cleanA := startMockSSHSFTPServer(t)
	defer cleanA()
	portB, rootB, cleanB := startMockSSHSFTPServer(t)
	defer cleanB()

	srv, _ := setupTestMCPServer(t, Guardrails{BlockDangerous: true})
	seedNamedSFTPSession(t, srv, "host-a", "node-alpha", portA)
	seedNamedSFTPSession(t, srv, "host-b", "node-beta", portB)

	payload := bytes.Repeat([]byte{0xde, 0xad, 0xbe, 0xef, 0x00, 0xff}, 64*1024) // 384 KiB
	wantHash := sha256Hex(payload)
	srcPath := rootA + "/artifacts/model.bin"
	if err := os.MkdirAll(filepath.Dir(filepath.FromSlash(srcPath)), 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.WriteFile(filepath.FromSlash(srcPath), payload, 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}

	// 1. Sync host-to-host transfer: node-alpha -> node-beta
	dstPath := rootB + "/deployed/model.bin"
	txRes, err := srv.InvokeTool("http", "ssh_transfer_file", map[string]interface{}{
		"src_host":    "node-alpha",
		"src_path":    srcPath,
		"dst_host":    "node-beta",
		"dst_path":    dstPath,
		"create_dirs": true,
		"mode":        "0644",
	})
	if err != nil {
		t.Fatalf("ssh_transfer_file failed: %v", err)
	}
	tm := txRes.(map[string]interface{})
	if tm["success"] != true || tm["sha256"] != wantHash || tm["bytes_transferred"] != int64(len(payload)) {
		t.Fatalf("unexpected ssh_transfer_file result: %+v", tm)
	}
	gotB, err := os.ReadFile(filepath.FromSlash(dstPath))
	if err != nil || !bytes.Equal(gotB, payload) {
		t.Fatalf("destination bytes mismatch (err=%v)", err)
	}

	// 2. Async host-to-host transfer: node-beta -> node-alpha (different path)
	dstPathAsync := rootA + "/mirror/model_copy.bin"
	launchRes, err := srv.InvokeTool("http", "ssh_transfer_file_async", map[string]interface{}{
		"src_host": "node-beta",
		"src_path": dstPath,
		"dst_host": "node-alpha",
		"dst_path": dstPathAsync,
	})
	if err != nil {
		t.Fatalf("ssh_transfer_file_async failed: %v", err)
	}
	lm := launchRes.(map[string]interface{})
	taskID, _ := lm["task_id"].(string)
	if taskID == "" || lm["kind"] != "transfer" {
		t.Fatalf("unexpected async transfer launch: %+v", lm)
	}

	var finalStatus map[string]interface{}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		gRes, gErr := srv.InvokeTool("http", "ssh_get_task", map[string]interface{}{
			"task_id": taskID,
		})
		if gErr != nil {
			t.Fatalf("ssh_get_task failed: %v", gErr)
		}
		finalStatus = gRes.(map[string]interface{})
		if finalStatus["status"] != "running" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if finalStatus["status"] != "completed" || finalStatus["sha256"] != wantHash || finalStatus["bytes_transferred"] != int64(len(payload)) {
		t.Fatalf("async host-to-host transfer did not complete properly: %+v", finalStatus)
	}

	// Confirm task appears in ssh_list_tasks
	listRes, err := srv.InvokeTool("http", "ssh_list_tasks", map[string]interface{}{"limit": 10})
	if err != nil {
		t.Fatalf("ssh_list_tasks failed: %v", err)
	}
	found := false
	for _, item := range listRes.([]map[string]interface{}) {
		if item["id"] == taskID && item["kind"] == "transfer" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected transfer task %s in ssh_list_tasks", taskID)
	}
}

func TestMCPTransfer_GuardrailsScopesAndAsyncCancel(t *testing.T) {
	port, remoteRoot, cleanup := startMockSSHSFTPServer(t)
	defer cleanup()

	// 1. MaxTransferBytes enforcement
	srv, _ := setupTestMCPServer(t, Guardrails{
		BlockDangerous:   true,
		MaxTransferBytes: 64,
	})
	seedNamedSFTPSession(t, srv, "sftp-1", "sftp-box", port)

	_, err := srv.InvokeTool("http", "ssh_upload_file", map[string]interface{}{
		"host_or_id":     "sftp-box",
		"content_base64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("A"), 128)),
		"remote_path":    remoteRoot + "/big.bin",
	})
	if err == nil || !strings.Contains(err.Error(), "size limit exceeded") {
		t.Fatalf("expected size limit exceeded error, got: %v", err)
	}

	// 2. Read-only mode blocks upload & host-to-host transfer
	roSrv, _ := setupTestMCPServer(t, Guardrails{
		BlockDangerous: true,
		ReadOnly:       true,
	})
	seedNamedSFTPSession(t, roSrv, "sftp-1", "sftp-box", port)

	for _, tc := range []struct {
		tool string
		args map[string]interface{}
	}{
		{"ssh_upload_file", map[string]interface{}{"host_or_id": "sftp-box", "content_base64": base64.StdEncoding.EncodeToString([]byte("x")), "remote_path": remoteRoot + "/a"}},
		{"ssh_upload_file_async", map[string]interface{}{"host_or_id": "sftp-box", "content_base64": base64.StdEncoding.EncodeToString([]byte("x")), "remote_path": remoteRoot + "/b"}},
		{"ssh_transfer_file", map[string]interface{}{"src_host": "sftp-box", "src_path": remoteRoot + "/a", "dst_host": "sftp-box", "dst_path": remoteRoot + "/c"}},
		{"ssh_transfer_file_async", map[string]interface{}{"src_host": "sftp-box", "src_path": remoteRoot + "/a", "dst_host": "sftp-box", "dst_path": remoteRoot + "/d"}},
	} {
		_, err := roSrv.InvokeTool("http", tc.tool, tc.args)
		if err == nil || !strings.Contains(err.Error(), "guardrail blocked") {
			t.Errorf("expected read-only guardrail block on %s, got: %v", tc.tool, err)
		}
	}

	// 3. Scope enforcement: sftp:write-only cannot read source in ssh_transfer_file; sftp:read+sftp:write can
	writeOnlyCtx := model.WithPrincipal(context.Background(), &model.Principal{
		Kind: model.PrincipalToken,
		Name: "write-only",
		Token: &model.APIToken{
			Name:        "write-only",
			Permissions: []string{model.ScopeSFTPWrite},
		},
	})
	_, err = srv.InvokeToolWithContext(writeOnlyCtx, "http", "ssh_transfer_file", map[string]interface{}{
		"src_host": "sftp-box",
		"src_path": remoteRoot + "/src.bin",
		"dst_host": "sftp-box",
		"dst_path": remoteRoot + "/dst.bin",
	})
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected permission denied for sftp:write-only token on ssh_transfer_file, got: %v", err)
	}

	// 4. Async upload mid-flight cancellation cleans up remote temp files
	unboundedSrv, _ := setupTestMCPServer(t, Guardrails{BlockDangerous: true})
	seedNamedSFTPSession(t, unboundedSrv, "sftp-1", "sftp-box", port)

	slowStarted := make(chan struct{})
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write(bytes.Repeat([]byte("Z"), 8192))
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case <-slowStarted:
		default:
			close(slowStarted)
		}
		<-r.Context().Done()
	}))
	defer slowSrv.Close()

	slowRemote := remoteRoot + "/cancelled.bin"
	startRes, err := unboundedSrv.InvokeTool("http", "ssh_upload_file_async", map[string]interface{}{
		"host_or_id":  "sftp-box",
		"source_url":  slowSrv.URL + "/slow.bin",
		"remote_path": slowRemote,
	})
	if err != nil {
		t.Fatalf("slow async upload launch failed: %v", err)
	}
	taskID := startRes.(map[string]interface{})["task_id"].(string)

	select {
	case <-slowStarted:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for slow HTTP stream")
	}

	cancelRes, err := unboundedSrv.InvokeTool("http", "ssh_cancel_task", map[string]interface{}{
		"task_id": taskID,
	})
	if err != nil {
		t.Fatalf("ssh_cancel_task failed: %v", err)
	}
	cm := cancelRes.(map[string]interface{})
	if cm["cancelled"] != true || cm["status"] != "cancelled" {
		t.Fatalf("expected cancelled=true, got: %+v", cm)
	}

	time.Sleep(100 * time.Millisecond)
	if _, statErr := os.Stat(filepath.FromSlash(slowRemote)); statErr == nil {
		t.Errorf("cancelled upload should not have committed %s", slowRemote)
	}
}

func TestMCPTransfer_URLAliasAndWindowsBackslashPath(t *testing.T) {
	port, remoteRoot, cleanup := startMockSSHSFTPServer(t)
	defer cleanup()

	srv, _ := setupTestMCPServer(t, Guardrails{BlockDangerous: true})
	seedNamedSFTPSession(t, srv, "sftp-win-1", "sftp-box", port)

	payload := []byte("PK\x03\x04strata-poly-release-zip-bytes")
	wantHash := sha256Hex(payload)

	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer httpSrv.Close()

	targetPath := filepath.FromSlash(remoteRoot) + string(filepath.Separator) + "strata-poly" + string(filepath.Separator) + "_poly16.zip"
	startRes, err := srv.InvokeTool("http", "ssh_upload_file_async", map[string]interface{}{
		"host":        "sftp-box",
		"remote_path": targetPath,
		"url":         httpSrv.URL + "/_poly16.zip",
	})
	if err != nil {
		t.Fatalf("ssh_upload_file_async with url alias failed: %v", err)
	}
	taskID := startRes.(map[string]interface{})["task_id"].(string)

	var finalStatus map[string]interface{}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		gRes, gErr := srv.InvokeTool("http", "ssh_get_task", map[string]interface{}{
			"task_id": taskID,
		})
		if gErr != nil {
			t.Fatalf("ssh_get_task failed: %v", gErr)
		}
		finalStatus = gRes.(map[string]interface{})
		if finalStatus["status"] != "running" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if finalStatus["status"] != "completed" || finalStatus["sha256"] != wantHash {
		t.Fatalf("expected async upload via url alias + backslash path to complete, got: %+v", finalStatus)
	}
}

func TestMCPParameterAliases(t *testing.T) {
	portA, rootA, cleanA := startMockSSHSFTPServer(t)
	defer cleanA()
	portB, rootB, cleanB := startMockSSHSFTPServer(t)
	defer cleanB()

	srv, _ := setupTestMCPServer(t, Guardrails{BlockDangerous: true})
	seedNamedSFTPSession(t, srv, "alias-a", "sftp-a", portA)
	seedNamedSFTPSession(t, srv, "alias-b", "sftp-b", portB)

	filePath := rootA + "/alias_test.txt"
	dstPath := rootB + "/alias_copied.txt"

	// 1. ssh_write_file using "host" + "remote_path" aliases
	if _, err := srv.InvokeTool("http", "ssh_write_file", map[string]interface{}{
		"host":        "sftp-a",
		"remote_path": filePath,
		"content":     "hello aliases",
	}); err != nil {
		t.Fatalf("ssh_write_file with aliases failed: %v", err)
	}

	// 2. ssh_read_file using "host" + "remote_path" aliases
	rRes, err := srv.InvokeTool("http", "ssh_read_file", map[string]interface{}{
		"host":        "sftp-a",
		"remote_path": filePath,
	})
	if err != nil || rRes.(map[string]interface{})["content"] != "hello aliases" {
		t.Fatalf("ssh_read_file with aliases failed: %v (%+v)", err, rRes)
	}

	// 3. ssh_transfer_file using source_host/source_path/dest_host/dest_path aliases
	txRes, err := srv.InvokeTool("http", "ssh_transfer_file", map[string]interface{}{
		"source_host": "sftp-a",
		"source_path": filePath,
		"dest_host":   "sftp-b",
		"dest_path":   dstPath,
	})
	if err != nil || txRes.(map[string]interface{})["sha256"] != sha256Hex([]byte("hello aliases")) {
		t.Fatalf("ssh_transfer_file with aliases failed: %v (%+v)", err, txRes)
	}

	// 4. ssh_list_dir & ssh_file_action(remove) aliases
	if _, err := srv.InvokeTool("http", "ssh_list_dir", map[string]interface{}{
		"host":        "sftp-a",
		"remote_path": rootA,
	}); err != nil {
		t.Fatalf("ssh_list_dir with aliases failed: %v", err)
	}
	if _, err := srv.InvokeTool("http", "ssh_file_action", map[string]interface{}{
		"host":        "sftp-a",
		"action":      "remove",
		"remote_path": filePath,
	}); err != nil {
		t.Fatalf("ssh_file_action(remove) alias failed: %v", err)
	}
	if _, statErr := os.Stat(filepath.FromSlash(filePath)); !os.IsNotExist(statErr) {
		t.Errorf("expected %s to be deleted via action=remove alias", filePath)
	}
}
