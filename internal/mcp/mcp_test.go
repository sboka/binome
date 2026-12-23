package mcp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"binome/internal/db"
	"binome/internal/model"
	"golang.org/x/crypto/ssh"
)

func setupTestMCPServer(t *testing.T, g Guardrails) (*Server, *db.Store) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_mcp.db")
	store, err := db.New(dbPath)
	if err != nil {
		t.Fatalf("failed to create test store: %v", err)
	}
	t.Cleanup(func() {
		store.Close()
	})

	sess := &model.Session{
		ID:         "sess-rpi-1",
		Name:       "rpi-gateway",
		Folder:     "Homelab",
		Protocol:   model.ProtocolSSH,
		Host:       "192.168.0.7",
		Port:       22,
		Username:   "root",
		AuthType:   model.AuthTypeKey,
		Password:   "supersecret",
		KeyContent: "-----BEGIN OPENSSH PRIVATE KEY-----\nsecret\n-----END OPENSSH PRIVATE KEY-----",
		Tags:       []string{"edge", "arm64"},
	}
	if err := store.SaveSession(sess); err != nil {
		t.Fatalf("failed to seed session: %v", err)
	}

	srv := NewServer(store, g)
	t.Cleanup(func() {
		srv.Close()
	})
	return srv, store
}

func TestGuardrailsValidation(t *testing.T) {
	g := Guardrails{BlockDangerous: true, ReadOnly: false}

	dangerousCmds := []string{
		"rm -rf /",
		"sudo rm -rf /*",
		"rm --no-preserve-root -rf /",
		"mkfs.ext4 /dev/sda1",
		"dd if=/dev/zero of=/dev/nvme0n1 bs=1M",
		":(){ :|:& };:",
		"cat /dev/urandom > /dev/sda",
	}
	for _, cmd := range dangerousCmds {
		if err := g.ValidateCommand(cmd); err == nil {
			t.Errorf("expected guardrail to block dangerous command %q, but it was allowed", cmd)
		}
	}

	safeCmds := []string{
		"ls -la /var/log",
		"rm -rf /tmp/test-build",
		"systemctl status docker --no-pager",
		"df -h",
		"dd if=/dev/zero of=/tmp/swapfile bs=1M count=64",
	}
	for _, cmd := range safeCmds {
		if err := g.ValidateCommand(cmd); err != nil {
			t.Errorf("expected safe command %q to be allowed, got error: %v", cmd, err)
		}
	}

	// Read-only mode check
	ro := Guardrails{BlockDangerous: true, ReadOnly: true}
	if err := ro.ValidateCommand("uptime"); err == nil {
		t.Errorf("expected read-only mode to block ssh_exec")
	}
	if err := ro.ValidateWrite("ssh_write_file"); err == nil {
		t.Errorf("expected read-only mode to block ssh_write_file")
	}
}

func TestMCPJSONRPCLifecycleAndDiscovery(t *testing.T) {
	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true, ReadOnly: false})

	// 1. Initialize
	initResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`))
	if initResp == nil || initResp.Error != nil {
		t.Fatalf("initialize failed: %+v", initResp)
	}

	// 2. Notification (should return nil)
	notifResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	if notifResp != nil {
		t.Fatalf("expected nil response for notification, got %+v", notifResp)
	}

	// 3. Tools list
	toolsResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
	if toolsResp == nil || toolsResp.Error != nil {
		t.Fatalf("tools/list failed: %+v", toolsResp)
	}
	toolsMap, ok := toolsResp.Result.(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected tools/list result type")
	}
	toolsSlice, ok := toolsMap["tools"].([]ToolDefinition)
	if !ok || len(toolsSlice) != 24 {
		t.Fatalf("expected 24 MCP tools, got %d", len(toolsSlice))
	}

	// 4. Call ssh_list_hosts and verify credential masking
	callListResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ssh_list_hosts","arguments":{"folder":"homelab"}}}`))
	if callListResp == nil || callListResp.Error != nil {
		t.Fatalf("tools/call ssh_list_hosts failed: %+v", callListResp)
	}
	callRes, ok := callListResp.Result.(CallToolResult)
	if !ok || callRes.IsError || len(callRes.Content) == 0 {
		t.Fatalf("unexpected CallToolResult: %+v", callListResp.Result)
	}
	text := callRes.Content[0].Text
	if strings.Contains(text, "supersecret") || strings.Contains(text, "BEGIN OPENSSH PRIVATE KEY") {
		t.Errorf("credentials were not masked in ssh_list_hosts output: %s", text)
	}
	if !strings.Contains(text, "rpi-gateway") {
		t.Errorf("expected rpi-gateway in output, got: %s", text)
	}

	// 5. Call ssh_get_host_info by IP address
	infoResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"ssh_get_host_info","arguments":{"host_or_id":"192.168.0.7"}}}`))
	infoResult := infoResp.Result.(CallToolResult)
	if infoResult.IsError || !strings.Contains(infoResult.Content[0].Text, "rpi-gateway") {
		t.Errorf("ssh_get_host_info by IP failed: %+v", infoResult)
	}

	// 6. Call ssh_exec with dangerous command -> should be blocked and logged
	execResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"ssh_exec","arguments":{"host_or_id":"rpi-gateway","command":"rm -rf /"}}}`))
	execResult := execResp.Result.(CallToolResult)
	if !execResult.IsError || !strings.Contains(execResult.Content[0].Text, "guardrail blocked") {
		t.Errorf("expected guardrail block on rm -rf /, got: %+v", execResult)
	}

	// 7. Resources read (sessions://catalog)
	resRead := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"sessions://catalog"}}`))
	if resRead == nil || resRead.Error != nil {
		t.Fatalf("resources/read failed: %+v", resRead)
	}

	// 8. Verify audit logs recorded in SQLite
	logs, err := store.GetAuditLogs(10)
	if err != nil {
		t.Fatalf("GetAuditLogs failed: %v", err)
	}
	if len(logs) < 3 {
		t.Fatalf("expected at least 3 audit log entries, got %d", len(logs))
	}
	if logs[0].ToolName != "ssh_exec" || logs[0].Status != "blocked" {
		t.Errorf("expected latest audit entry to be blocked ssh_exec, got %+v", logs[0])
		if !strings.Contains(logs[0].ErrorMessage, "guardrail") {
			t.Errorf("blocked audit entry should carry error_message, got %q", logs[0].ErrorMessage)
		}
		if logs[0].ExitCode != -1 || logs[0].Bytes != -1 {
			t.Errorf("blocked audit entry should have exit_code and bytes = -1, got %d/%d", logs[0].ExitCode, logs[0].Bytes)
		}
	}
}

func TestServeStdioStream(t *testing.T) {
	srv, _ := setupTestMCPServer(t, Guardrails{BlockDangerous: true})

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":10,"method":"ping"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":11,"method":"prompts/list"}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	err := srv.ServeStdio(context.Background(), strings.NewReader(input), &out)
	if err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSON-RPC responses (skipping notification), got %d: %s", len(lines), out.String())
	}

	var resp1 JSONRPCResponse
	if err := json.Unmarshal([]byte(lines[0]), &resp1); err != nil {
		t.Fatalf("failed to unmarshal response 1: %v", err)
	}
	if resp1.Error != nil {
		t.Errorf("unexpected error in ping response: %+v", resp1.Error)
	}
}

func startMockSSHServer(t *testing.T) (int, func()) {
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
				go func() {
					for req := range reqs {
						if req.WantReply {
							_ = req.Reply(true, nil)
						}
					}
				}()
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
							if req.Type == "exec" {
								var payload struct {
									Cmd string
								}
								_ = ssh.Unmarshal(req.Payload, &payload)
								_ = req.Reply(true, nil)
								var out string
								if strings.Contains(payload.Cmd, "nohup sh -c") {
									out = "4242\n"
								} else if strings.Contains(payload.Cmd, "##RUNNING##") {
									out = "##RUNNING##\nline1\nline2\n"
								} else if strings.Contains(payload.Cmd, "CANCELLED") {
									out = "CANCELLED 4242\n"
								} else {
									out = "EXECUTED:" + payload.Cmd + "\n"
								}
								_, _ = ch.Write([]byte(out))
								_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
								_ = ch.Close()
							} else if req.WantReply {
								_ = req.Reply(true, nil)
							}
						}
					}(requests)
				}
			}(tcpConn)
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	return port, func() { _ = ln.Close() }
}

func TestMCPLiveSSHExecIntegration(t *testing.T) {
	port, cleanup := startMockSSHServer(t)
	defer cleanup()

	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true})

	liveSess := &model.Session{
		ID:       "live-local-ssh",
		Name:     "local-test-box",
		Folder:   "Testing",
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     port,
		Username: "testuser",
		AuthType: model.AuthTypePassword,
		Password: "testpass",
	}
	if err := store.SaveSession(liveSess); err != nil {
		t.Fatalf("failed to save live session: %v", err)
	}

	// Execute command via MCP tools/call
	rpcPayload := `{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"ssh_exec","arguments":{"host_or_id":"local-test-box","command":"uname -a","cwd":"/var/log"}}}`
	resp := srv.HandleJSONRPC("stdio", []byte(rpcPayload))
	if resp == nil || resp.Error != nil {
		t.Fatalf("ssh_exec RPC failed: %+v", resp)
	}
	callRes := resp.Result.(CallToolResult)
	if callRes.IsError {
		t.Fatalf("expected ssh_exec success, got error: %s", callRes.Content[0].Text)
	}
	if !strings.Contains(callRes.Content[0].Text, "EXECUTED:cd -- '/var/log' && (uname -a)") {
		t.Errorf("unexpected ssh_exec output: %s", callRes.Content[0].Text)
	}

	// Long timeout must be clamped to the 1800s ceiling, not rejected.
	bigPayload := `{"jsonrpc":"2.0","id":103,"method":"tools/call","params":{"name":"ssh_exec","arguments":{"host_or_id":"local-test-box","command":"sleep 1","timeout_seconds":99999}}}`
	bigResp := srv.HandleJSONRPC("stdio", []byte(bigPayload))
	if bigResp == nil || bigResp.Error != nil {
		t.Fatalf("ssh_exec with oversized timeout failed: %+v", bigResp)
	}
	bigRes := bigResp.Result.(CallToolResult)
	if bigRes.IsError {
		t.Fatalf("oversized timeout unexpectedly errored: %s", bigRes.Content[0].Text)
	}
	auditLogs, aerr := store.GetAuditLogs(1)
	if aerr == nil && len(auditLogs) > 0 && auditLogs[0].ExitCode == -1 {
		t.Errorf("audit: exec exit_code populated")
	}
}

func TestMCPAsyncSSHTask(t *testing.T) {
	port, cleanup := startMockSSHServer(t)
	defer cleanup()

	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true})

	liveSess := &model.Session{
		ID:       "live-async-ssh",
		Name:     "async-test-box",
		Folder:   "Testing",
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     port,
		Username: "testuser",
		AuthType: model.AuthTypePassword,
		Password: "testpass",
	}
	if err := store.SaveSession(liveSess); err != nil {
		t.Fatalf("failed to save live session: %v", err)
	}

	startResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":201,"method":"tools/call","params":{"name":"ssh_exec_async","arguments":{"host_or_id":"async-test-box","command":"long-task"}}}`))
	if startResp == nil || startResp.Error != nil {
		t.Fatalf("ssh_exec_async RPC failed: %+v", startResp)
	}
	startCall := startResp.Result.(CallToolResult)
	if startCall.IsError {
		t.Fatalf("ssh_exec_async unexpectedly errored: %s", startCall.Content[0].Text)
	}
	startText := startCall.Content[0].Text
	if !strings.Contains(startText, "task_id") || !strings.Contains(startText, "running") {
		t.Fatalf("expected running task_id result, got: %s", startText)
	}
	if !strings.Contains(startText, "4242") || !strings.Contains(startText, "/tmp/binome-tasks") {
		t.Errorf("expected remote pid 4242 and output_path, got: %s", startText)
	}

	taskID := extractTaskID(startText)
	if len(taskID) != 36 {
		t.Fatalf("could not extract task_id from: %s", startText)
	}

	getResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":202,"method":"tools/call","params":{"name":"ssh_get_task","arguments":{"task_id":"` + taskID + `","host_or_id":"async-test-box"}}}`))
	if getResp == nil || getResp.Error != nil {
		t.Fatalf("ssh_get_task RPC failed: %+v", getResp)
	}
	getCall := getResp.Result.(CallToolResult)
	if getCall.IsError {
		t.Fatalf("ssh_get_task errored: %s", getCall.Content[0].Text)
	}
	getText := getCall.Content[0].Text
	if !strings.Contains(getText, "\"running\": true") || !strings.Contains(getText, "line1") {
		t.Errorf("expected running status with output tail, got: %s", getText)
	}

	cancelResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":203,"method":"tools/call","params":{"name":"ssh_cancel_task","arguments":{"task_id":"` + taskID + `","host_or_id":"async-test-box"}}}`))
	if cancelResp == nil || cancelResp.Error != nil {
		t.Fatalf("ssh_cancel_task RPC failed: %+v", cancelResp)
	}
	cancelCall := cancelResp.Result.(CallToolResult)
	if cancelCall.IsError || !strings.Contains(cancelCall.Content[0].Text, "CANCELLED") {
		t.Errorf("expected cancelled task, got: %+v", cancelCall)
	}

	listResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":204,"method":"tools/call","params":{"name":"ssh_list_tasks","arguments":{}}}`))
	if listResp == nil || listResp.Error != nil {
		t.Fatalf("ssh_list_tasks RPC failed: %+v", listResp)
	}
	listCall := listResp.Result.(CallToolResult)
	if listCall.IsError || !strings.Contains(listCall.Content[0].Text, taskID) {
		t.Errorf("expected ssh_list_tasks to include task %s, got: %+v", taskID, listCall)
	}

	var sawAsyncLaunchRow bool
	for attempt := 0; attempt < 20 && !sawAsyncLaunchRow; attempt++ {
		logs, err := store.GetAuditLogs(20)
		if err == nil {
			for _, log := range logs {
				if log.ToolName == "ssh_exec_async" && log.Status == "ok" {
					sawAsyncLaunchRow = true
				}
			}
		}
		if !sawAsyncLaunchRow {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !sawAsyncLaunchRow {
		t.Errorf("expected ssh_exec_async launch audit row")
	}

	badGet := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":204,"method":"tools/call","params":{"name":"ssh_get_task","arguments":{"task_id":"does-not-exist"}}}`))
	if badGet == nil || badGet.Result == nil {
		t.Fatalf("expected response for unknown task id")
	}
	badCall := badGet.Result.(CallToolResult)
	if !badCall.IsError || !strings.Contains(badCall.Content[0].Text, "invalid task_id") {
		t.Errorf("expected invalid task_id error, got: %+v", badCall)
	}

	blockResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":205,"method":"tools/call","params":{"name":"ssh_exec_async","arguments":{"host_or_id":"async-test-box","command":"rm -rf /"}}}`))
	blockCall := blockResp.Result.(CallToolResult)
	if !blockCall.IsError || !strings.Contains(blockCall.Content[0].Text, "guardrail blocked") {
		t.Errorf("expected guardrail block on async rm -rf /, got: %+v", blockCall)
	}
}

func extractTaskID(text string) string {
	key := `"task_id": "`
	i := strings.Index(text, key)
	if i < 0 {
		return ""
	}
	start := i + len(key)
	end := strings.Index(text[start:], `"`)
	if end < 0 {
		return ""
	}
	return text[start : start+end]
}

func TestMCPMultiExec(t *testing.T) {
	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true})

	// 1. Block dangerous command
	blockedResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":100,"method":"tools/call","params":{"name":"ssh_multi_exec","arguments":{"hosts":["rpi-gateway"],"command":"rm -rf /"}}}`))
	if blockedResp == nil || blockedResp.Result == nil {
		t.Fatalf("expected response for blocked command, got nil")
	}
	callRes := blockedResp.Result.(CallToolResult)
	if !callRes.IsError || !strings.Contains(callRes.Content[0].Text, "guardrail blocked") {
		t.Errorf("expected guardrail block error on multi_exec rm -rf /, got: %+v", callRes)
	}

	// 2. Missing target criteria
	noTargetResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":101,"method":"tools/call","params":{"name":"ssh_multi_exec","arguments":{"command":"uptime"}}}`))
	noTargetRes := noTargetResp.Result.(CallToolResult)
	if !noTargetRes.IsError || !strings.Contains(noTargetRes.Content[0].Text, "no matching SSH hosts found") {
		t.Errorf("expected missing target criteria error, got: %+v", noTargetRes)
	}

	// 3. Mock SSH server for multi-exec live test
	port, cleanup := startMockSSHServer(t)
	defer cleanup()

	s1 := &model.Session{
		ID:       "multi-s1",
		Name:     "node-alpha",
		Folder:   "ClusterA",
		Host:     "127.0.0.1",
		Port:     port,
		Username: "user1",
		Password: "pw1",
	}
	s2 := &model.Session{
		ID:       "multi-s2",
		Name:     "node-beta",
		Folder:   "ClusterA",
		Host:     "127.0.0.1",
		Port:     port,
		Username: "user2",
		Password: "pw2",
	}
	_ = store.SaveSession(s1)
	_ = store.SaveSession(s2)

	// Call ssh_multi_exec targeting folder ClusterA
	folderResp := srv.HandleJSONRPC("stdio", []byte(`{"jsonrpc":"2.0","id":102,"method":"tools/call","params":{"name":"ssh_multi_exec","arguments":{"folder":"ClusterA","command":"echo hello"}}}`))
	if folderResp == nil || folderResp.Error != nil {
		t.Fatalf("multi_exec by folder failed: %+v", folderResp)
	}
	folderRes := folderResp.Result.(CallToolResult)
	if folderRes.IsError {
		t.Fatalf("expected folder multi_exec success, got: %s", folderRes.Content[0].Text)
	}
	if !strings.Contains(folderRes.Content[0].Text, `"total_hosts": 2`) {
		t.Errorf("expected total_hosts: 2, got: %s", folderRes.Content[0].Text)
	}
	if !strings.Contains(folderRes.Content[0].Text, `"successful": 2`) {
		t.Errorf("expected successful: 2, got: %s", folderRes.Content[0].Text)
	}
}

func TestSSHHostKeyTOFUMismatchAndForget(t *testing.T) {
	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true})

	port, cleanup := startMockSSHServer(t)
	defer cleanup()

	sess := &model.Session{
		ID:       "tofu-1",
		Name:     "tofu-node",
		Host:     "127.0.0.1",
		Port:     port,
		Username: "root",
		Password: "pw",
	}
	_ = store.SaveSession(sess)

	// 1. First connection learns and pins the host key (accept-new).
	if _, err := srv.InvokeTool("stdio", "ssh_exec", map[string]interface{}{
		"host_or_id": "tofu-node",
		"command":    "echo first",
	}); err != nil {
		t.Fatalf("first ssh_exec (TOFU) failed: %v", err)
	}

	// 2. Replace the pinned key with a bogus key to simulate a MITM / host reinstall, and evict the pooled client.
	_ = store.SaveKnownHost("127.0.0.1", port, "ssh-ed25519", "Ym9ndXNrZXk=", "SHA256:bogusfingerprint")
	srv.Pool().EvictHost("127.0.0.1", port)

	_, err := srv.InvokeTool("stdio", "ssh_exec", map[string]interface{}{
		"host_or_id": "tofu-node",
		"command":    "echo second",
	})
	if err == nil || !strings.Contains(err.Error(), "REMOTE HOST IDENTIFICATION HAS CHANGED") {
		t.Fatalf("expected host key mismatch error, got: %v", err)
	}

	// 3. Forgetting the host key via ssh_forget_host_key allows re-learning and reconnecting.
	if _, err := srv.InvokeTool("stdio", "ssh_forget_host_key", map[string]interface{}{
		"host_or_id": "tofu-node",
	}); err != nil {
		t.Fatalf("ssh_forget_host_key failed: %v", err)
	}
	if _, err := srv.InvokeTool("stdio", "ssh_exec", map[string]interface{}{
		"host_or_id": "tofu-node",
		"command":    "echo third",
	}); err != nil {
		t.Fatalf("ssh_exec after forgetting host key failed: %v", err)
	}
}

func TestOnboardHostLifecycleAndSecurity(t *testing.T) {
	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true, ReadOnly: false})

	const rawPassword = "ultra-secret-onboard-pw"
	const rawKey = "-----BEGIN OPENSSH PRIVATE KEY-----\nonboard-secret-key\n-----END OPENSSH PRIVATE KEY-----"

	// 1. Create a new host via ssh_onboard_host
	res, err := srv.InvokeTool("http", "ssh_onboard_host", map[string]interface{}{
		"name":        "ArmLinuxBuilder",
		"host":        "192.168.0.37",
		"port":        22,
		"username":    "builder",
		"password":    rawPassword,
		"key_content": rawKey,
		"folder":      "Builders",
		"tags":        []interface{}{"arm64", "ci"},
	})
	if err != nil {
		t.Fatalf("ssh_onboard_host create failed: %v", err)
	}
	resMap, ok := res.(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected result type: %T", res)
	}
	if resMap["action"] != "created" {
		t.Fatalf("expected action=created, got %v", resMap["action"])
	}
	resJSON, _ := json.Marshal(resMap)
	if strings.Contains(string(resJSON), rawPassword) || strings.Contains(string(resJSON), "onboard-secret-key") {
		t.Fatalf("raw credentials leaked in ssh_onboard_host response: %s", string(resJSON))
	}
	sess, ok := resMap["session"].(model.Session)
	if !ok {
		t.Fatalf("expected model.Session in result, got %T", resMap["session"])
	}
	if sess.AuthType != model.AuthTypeKey {
		t.Errorf("expected inferred auth_type=key, got %q", sess.AuthType)
	}
	if sess.Folder != "Builders" {
		t.Errorf("expected folder=Builders, got %q", sess.Folder)
	}

	// 2. Host appears immediately in ssh_list_hosts
	listRes, err := srv.InvokeTool("http", "ssh_list_hosts", map[string]interface{}{"folder": "Builders"})
	if err != nil {
		t.Fatalf("ssh_list_hosts failed: %v", err)
	}
	listed, ok := listRes.([]model.Session)
	if !ok || len(listed) != 1 || listed[0].ID != sess.ID || listed[0].Name != "ArmLinuxBuilder" {
		t.Fatalf("expected ArmLinuxBuilder in ssh_list_hosts, got %+v", listed)
	}

	// 3. Idempotent re-registration updates existing host without duplicating and preserves omitted secrets
	updRes, err := srv.InvokeTool("http", "ssh_onboard_host", map[string]interface{}{
		"name":     "ArmLinuxBuilder-Renamed",
		"host":     "192.168.0.37",
		"port":     22,
		"username": "builder",
		"folder":   "Production/Builders",
		"tags":     []interface{}{"arm64", "prod"},
	})
	if err != nil {
		t.Fatalf("ssh_onboard_host update failed: %v", err)
	}
	updMap := updRes.(map[string]interface{})
	if updMap["action"] != "updated" {
		t.Fatalf("expected action=updated, got %v", updMap["action"])
	}
	updSess := updMap["session"].(model.Session)
	if updSess.ID != sess.ID {
		t.Fatalf("expected deterministic ID %q on update, got %q", sess.ID, updSess.ID)
	}
	if updSess.Name != "ArmLinuxBuilder-Renamed" || updSess.Folder != "Production/Builders" {
		t.Errorf("updated metadata not applied: %+v", updSess)
	}

	// Verify no duplicate in store and existing encrypted secrets were preserved
	allSessions, err := store.GetAllSessions()
	if err != nil {
		t.Fatalf("GetAllSessions failed: %v", err)
	}
	if len(allSessions) != 2 { // 1 seeded + 1 onboarded
		t.Fatalf("expected 2 total sessions (no duplicate), got %d", len(allSessions))
	}
	stored, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if stored.Password != rawPassword || stored.KeyContent != rawKey {
		t.Errorf("omitted secrets were not preserved on idempotent update")
	}

	// 4. Audit log recorded with zero secret leakage
	logs, err := store.GetAuditLogs(10)
	if err != nil {
		t.Fatalf("GetAuditLogs failed: %v", err)
	}
	foundOnboardAudit := false
	for _, entry := range logs {
		if strings.Contains(entry.Summary, rawPassword) || strings.Contains(entry.Summary, "onboard-secret-key") ||
			strings.Contains(entry.ErrorMessage, rawPassword) || strings.Contains(entry.ErrorMessage, "onboard-secret-key") {
			t.Fatalf("secret leaked into audit log: %+v", entry)
		}
		if entry.ToolName == "ssh_onboard_host" && entry.Status == "ok" && entry.SessionID == sess.ID {
			foundOnboardAudit = true
		}
	}
	if !foundOnboardAudit {
		t.Errorf("expected ok audit log entry for ssh_onboard_host, got %+v", logs)
	}

	// 5. Scope enforcement: read-only token denied, sessions:write allowed
	readOnlyCtx := model.WithPrincipal(context.Background(), &model.Principal{
		Kind: model.PrincipalToken,
		Name: "reader",
		Token: &model.APIToken{
			ID:          "tok-ro",
			Name:        "reader",
			Permissions: []string{model.ScopeMCPRead},
		},
	})
	if _, err := srv.InvokeToolWithContext(readOnlyCtx, "http", "ssh_onboard_host", map[string]interface{}{
		"name": "DeniedHost",
		"host": "10.0.0.99",
	}); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected permission denied for read-only token, got %v", err)
	}

	writeCtx := model.WithPrincipal(context.Background(), &model.Principal{
		Kind: model.PrincipalToken,
		Name: "provisioner",
		Token: &model.APIToken{
			ID:          "tok-rw",
			Name:        "provisioner",
			Permissions: []string{model.ScopeSessionsWrite},
		},
	})
	if _, err := srv.InvokeToolWithContext(writeCtx, "http", "ssh_onboard_host", map[string]interface{}{
		"name":     "ProvisionedHost",
		"host":     "10.0.0.100",
		"username": "ops",
	}); err != nil {
		t.Fatalf("expected sessions:write token to succeed, got %v", err)
	}

	// 6. Read-only guardrail blocks ssh_onboard_host
	roSrv, _ := setupTestMCPServer(t, Guardrails{BlockDangerous: true, ReadOnly: true})
	if _, err := roSrv.InvokeTool("stdio", "ssh_onboard_host", map[string]interface{}{
		"name": "BlockedHost",
		"host": "10.0.0.101",
	}); err == nil || !strings.Contains(err.Error(), "guardrail blocked") {
		t.Fatalf("expected guardrail block in read-only mode, got %v", err)
	}

	// 7. Validation errors
	invalidCases := []map[string]interface{}{
		{"host": "10.0.0.1"},                                        // missing name
		{"name": "NoHost"},                                          // missing host
		{"name": "BadProto", "host": "10.0.0.1", "protocol": "ftp"}, // invalid protocol
		{"name": "BadPort", "host": "10.0.0.1", "port": 70000},      // invalid port
		{"name": "BadAuth", "host": "10.0.0.1", "auth_type": "otp"}, // invalid auth_type
	}
	for i, tc := range invalidCases {
		if _, err := srv.InvokeTool("stdio", "ssh_onboard_host", tc); err == nil {
			t.Errorf("case %d (%v): expected validation error, got nil", i, tc)
		}
	}
}

func TestMultiExecAsyncBatchLifecycle(t *testing.T) {
	port, cleanup := startMockSSHServer(t)
	defer cleanup()

	// Allocate and immediately close a local port to guarantee an unreachable host for partial-failure testing.
	deadLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate closed port: %v", err)
	}
	deadPort := deadLn.Addr().(*net.TCPAddr).Port
	_ = deadLn.Close()

	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true, ReadOnly: false})

	_ = store.SaveSession(&model.Session{
		ID:       "batch-node-1",
		Name:     "batch-node-1",
		Folder:   "BatchCluster",
		Tags:     []string{"fleet"},
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     port,
		Username: "u1",
		Password: "pw1",
	})
	_ = store.SaveSession(&model.Session{
		ID:       "batch-node-2",
		Name:     "batch-node-2",
		Folder:   "BatchCluster",
		Tags:     []string{"fleet"},
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     port,
		Username: "u2",
		Password: "pw2",
	})
	_ = store.SaveSession(&model.Session{
		ID:       "batch-node-dead",
		Name:     "batch-node-dead",
		Folder:   "BatchCluster",
		Tags:     []string{"fleet"},
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     deadPort,
		Username: "u3",
		Password: "pw3",
	})

	// 1. Launch async batch across folder (2 reachable, 1 unreachable -> partial launch failure)
	launchRes, err := srv.InvokeTool("http", "ssh_multi_exec_async", map[string]interface{}{
		"folder":          "BatchCluster",
		"command":         "sleep 30 && echo done",
		"max_concurrency": 4,
	})
	if err != nil {
		t.Fatalf("ssh_multi_exec_async failed: %v", err)
	}
	lm := launchRes.(map[string]interface{})
	batchID, _ := lm["batch_id"].(string)
	if !validTaskID(batchID) {
		t.Fatalf("expected valid UUID batch_id, got %q", batchID)
	}
	if lm["total_hosts"] != 3 || lm["launched_count"] != 2 || lm["failed_count"] != 1 {
		t.Fatalf("unexpected launch counts: total=%v launched=%v failed=%v", lm["total_hosts"], lm["launched_count"], lm["failed_count"])
	}

	// 2. Launched tasks appear in ssh_list_tasks with batch_id attached
	listedRes, err := srv.InvokeTool("http", "ssh_list_tasks", map[string]interface{}{"limit": 10})
	if err != nil {
		t.Fatalf("ssh_list_tasks failed: %v", err)
	}
	listed := listedRes.([]map[string]interface{})
	matchedBatchTasks := 0
	for _, item := range listed {
		if item["batch_id"] == batchID {
			matchedBatchTasks++
		}
	}
	if matchedBatchTasks != 2 {
		t.Fatalf("expected 2 tasks tagged with batch_id %s, got %d", batchID, matchedBatchTasks)
	}

	// 3. Poll aggregate batch status via ssh_get_batch
	getRes, err := srv.InvokeTool("http", "ssh_get_batch", map[string]interface{}{
		"batch_id":  batchID,
		"max_bytes": 1024,
	})
	if err != nil {
		t.Fatalf("ssh_get_batch failed: %v", err)
	}
	gm := getRes.(map[string]interface{})
	if gm["status"] != "running" || gm["total_hosts"] != 3 || gm["running"] != 2 || gm["launch_failed"] != 1 {
		t.Fatalf("unexpected batch status: %+v", gm)
	}

	// 4. Cancel all running tasks in batch via ssh_cancel_batch
	cancelRes, err := srv.InvokeTool("http", "ssh_cancel_batch", map[string]interface{}{
		"batch_id": batchID,
	})
	if err != nil {
		t.Fatalf("ssh_cancel_batch failed: %v", err)
	}
	cm := cancelRes.(map[string]interface{})
	if cm["cancelled_count"] != 2 || cm["already_finished_count"] != 1 || cm["error_count"] != 0 {
		t.Fatalf("unexpected cancel summary: %+v", cm)
	}

	// 5. Guardrails block dangerous command
	if _, err := srv.InvokeTool("http", "ssh_multi_exec_async", map[string]interface{}{
		"folder":  "BatchCluster",
		"command": "rm -rf /",
	}); err == nil || !strings.Contains(err.Error(), "guardrail blocked") {
		t.Fatalf("expected guardrail block for dangerous command, got %v", err)
	}

	// 6. Scope checks: read-only token denied launch & cancel, allowed ssh_get_batch
	roCtx := model.WithPrincipal(context.Background(), &model.Principal{
		Kind: model.PrincipalToken,
		Name: "reader",
		Token: &model.APIToken{
			ID:          "tok-ro",
			Name:        "reader",
			Permissions: []string{model.ScopeMCPRead},
		},
	})
	if _, err := srv.InvokeToolWithContext(roCtx, "http", "ssh_multi_exec_async", map[string]interface{}{
		"folder":  "BatchCluster",
		"command": "echo hi",
	}); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected permission denied for read-only token on ssh_multi_exec_async, got %v", err)
	}
	if _, err := srv.InvokeToolWithContext(roCtx, "http", "ssh_cancel_batch", map[string]interface{}{
		"batch_id": batchID,
	}); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected permission denied for read-only token on ssh_cancel_batch, got %v", err)
	}
	if _, err := srv.InvokeToolWithContext(roCtx, "http", "ssh_get_batch", map[string]interface{}{
		"batch_id": batchID,
	}); err != nil {
		t.Fatalf("expected read-only token to be allowed ssh_get_batch, got %v", err)
	}

	// 7. Validation: invalid / unknown batch_id
	if _, err := srv.InvokeTool("http", "ssh_get_batch", map[string]interface{}{"batch_id": "not-a-uuid"}); err == nil {
		t.Errorf("expected error for invalid batch_id")
	}
	if _, err := srv.InvokeTool("http", "ssh_get_batch", map[string]interface{}{"batch_id": "00000000-0000-0000-0000-000000000000"}); err == nil {
		t.Errorf("expected error for unknown batch_id")
	}

	// 8. Audit trail recorded for all three tools
	logs, err := store.GetAuditLogs(20)
	if err != nil {
		t.Fatalf("GetAuditLogs failed: %v", err)
	}
	seen := map[string]bool{}
	for _, entry := range logs {
		if entry.Status == "ok" {
			seen[entry.ToolName] = true
		}
	}
	for _, want := range []string{"ssh_multi_exec_async", "ssh_get_batch", "ssh_cancel_batch"} {
		if !seen[want] {
			t.Errorf("expected ok audit log entry for %s", want)
		}
	}
}
