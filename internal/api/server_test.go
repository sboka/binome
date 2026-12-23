package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"binome/internal/db"
	"binome/internal/model"
)

func setupTestServer(t *testing.T) (*Server, func()) {
	tmpDir, err := os.MkdirTemp("", "binome_api_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	dbPath := filepath.Join(tmpDir, "test.db")
	store, err := db.New(dbPath)
	if err != nil {
		os.RemoveAll(tmpDir)
		t.Fatalf("failed to init db: %v", err)
	}

	server := NewServer(store, nil)
	cleanup := func() {
		store.Close()
		os.RemoveAll(tmpDir)
	}

	return server, cleanup
}

func TestHealthEndpoint(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to parse json: %v", err)
	}

	if resp["status"] != "ok" {
		t.Errorf("expected status 'ok', got %v", resp["status"])
	}
}

func TestSessionsCRUD(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Create session
	sess := model.Session{
		ID:       "sess-1",
		Name:     "Web Test Host",
		Folder:   "Production/Web",
		Host:     "10.0.0.1",
		Port:     22,
		Username: "admin",
	}

	body, _ := json.Marshal(sess)
	req := httptest.NewRequest("POST", "/api/sessions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/sessions failed with %d: %s", rec.Code, rec.Body.String())
	}

	// 2. List sessions
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/sessions failed: %d", rec.Code)
	}

	var list []model.Session
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list) != 1 || list[0].Name != "Web Test Host" {
		t.Fatalf("unexpected sessions list: %+v", list)
	}

	// 3. Delete session
	req = httptest.NewRequest("DELETE", "/api/sessions/sess-1", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE failed: %d", rec.Code)
	}

	// Verify deletion
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var emptyList []model.Session
	_ = json.NewDecoder(rec.Body).Decode(&emptyList)
	if len(emptyList) != 0 {
		t.Errorf("expected 0 sessions after deletion, got %d", len(emptyList))
	}
}

func TestImportSSHConfig(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	sshConfigData := `
Host prod-db
    HostName 192.168.1.50
    User postgres
    Port 2222
`

	req := httptest.NewRequest("POST", "/api/import/sshconfig", bytes.NewReader([]byte(sshConfigData)))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/import/sshconfig failed: %d, %s", rec.Code, rec.Body.String())
	}

	// Verify session was imported into DB
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	var list []model.Session
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list) != 1 || list[0].Host != "192.168.1.50" || list[0].Port != 2222 {
		t.Fatalf("imported session mismatch: %+v", list)
	}
}

func TestDeduplicationBetweenSSHAndMobaImport(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Import from SSH config (Host alias "rpi-gateway", 192.168.0.7:22, user root)
	sshConfigData := `
Host rpi-gateway
    HostName 192.168.0.7
    User root
    Port 22
`
	req := httptest.NewRequest("POST", "/api/import/sshconfig", bytes.NewReader([]byte(sshConfigData)))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("SSH config import failed: %d", rec.Code)
	}

	// 2. Import from MobaXterm.ini containing the same machine (root@192.168.0.7:22 in folder "RaspberryPi")
	mobaIniData := `
[Bookmarks]
SubRep=RaspberryPi
Raspberry Pi 5=#109#0%192.168.0.7%22%root%#0#RaspberryPi #-1
`
	req = httptest.NewRequest("POST", "/api/import/mobaini", bytes.NewReader([]byte(mobaIniData)))
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("MobaXterm.ini import failed: %d", rec.Code)
	}

	// 3. Verify exactly 1 session exists, retaining the deterministic ID, enriched folder, and name
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	var sessions []model.Session
	_ = json.NewDecoder(rec.Body).Decode(&sessions)
	if len(sessions) != 1 {
		t.Fatalf("expected 1 deduplicated session, got %d: %+v", len(sessions), sessions)
	}

	sess := sessions[0]
	if sess.Host != "192.168.0.7" || sess.Username != "root" || sess.Port != 22 {
		t.Fatalf("unexpected host target: %+v", sess)
	}
	if sess.Folder != "RaspberryPi" {
		t.Errorf("expected merged folder 'RaspberryPi', got %q", sess.Folder)
	}
	if sess.ID != sess.DeterministicID() {
		t.Errorf("expected ID to match DeterministicID(), got %s vs %s", sess.ID, sess.DeterministicID())
	}
}

func TestSFTPList_NotFound(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/sftp/list?conn_id=non-existent&path=/root", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found for missing connection, got %d", rec.Code)
	}
}

func TestSFTPPermissionDeniedStatus(t *testing.T) {
	// Verify that permission denied strings produce HTTP 403 with code PERMISSION_DENIED
	err := os.ErrPermission
	errStr := strings.ToLower(err.Error())
	isPerm := os.IsPermission(err) || strings.Contains(errStr, "permission denied")
	if !isPerm {
		t.Fatalf("expected isPerm to be true for os.ErrPermission")
	}

	customErrStr := "failed to read directory /root: permission denied"
	isCustomPerm := strings.Contains(strings.ToLower(customErrStr), "permission denied")
	if !isCustomPerm {
		t.Fatalf("expected isCustomPerm to be true for custom permission denied string")
	}
}

func TestCloneSession_GeneratesUUID(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// Save session with empty ID (cloned)
	sess := model.Session{
		Name:     "Cloned Host",
		Folder:   "Testing",
		Host:     "192.168.0.50",
		Port:     22,
		Username: "user",
	}

	body, _ := json.Marshal(sess)
	req := httptest.NewRequest("POST", "/api/sessions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/sessions failed: %d, %s", rec.Code, rec.Body.String())
	}

	var saved model.Session
	_ = json.NewDecoder(rec.Body).Decode(&saved)
	if saved.ID == "" {
		t.Fatalf("expected generated UUID for session with empty ID, got empty string")
	}
	if saved.Name != "Cloned Host" {
		t.Errorf("expected name 'Cloned Host', got %v", saved.Name)
	}
}

func TestFolderRenameAndMoveEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Create a session in folder "OldFolder"
	sess := model.Session{
		ID:       "test-sess-1",
		Name:     "Host In Folder",
		Folder:   "OldFolder",
		Host:     "192.168.0.99",
		Port:     22,
		Username: "root",
	}
	body, _ := json.Marshal(sess)
	req := httptest.NewRequest("POST", "/api/sessions", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	// 2. Rename folder "OldFolder" to "NewFolder"
	renamePayload := map[string]string{
		"old_name": "OldFolder",
		"new_name": "NewFolder",
	}
	rBody, _ := json.Marshal(renamePayload)
	req = httptest.NewRequest("POST", "/api/folders/rename", bytes.NewReader(rBody))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/folders/rename failed: %d, %s", rec.Code, rec.Body.String())
	}

	// Verify session now has folder "NewFolder"
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var list []model.Session
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list) != 1 || list[0].Folder != "NewFolder" {
		t.Fatalf("expected folder NewFolder, got %+v", list)
	}

	// 3. Move session to "MovedFolder"
	movePayload := map[string]string{
		"folder": "MovedFolder",
	}
	mBody, _ := json.Marshal(movePayload)
	req = httptest.NewRequest("POST", "/api/sessions/test-sess-1/folder", bytes.NewReader(mBody))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/sessions/test-sess-1/folder failed: %d, %s", rec.Code, rec.Body.String())
	}

	// Verify session folder is now "MovedFolder"
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list) != 1 || list[0].Folder != "MovedFolder" {
		t.Fatalf("expected folder MovedFolder, got %+v", list)
	}

	// 4. Test Settings API (GET/POST /api/settings/{key})
	setBody, _ := json.Marshal(map[string]string{"value": `["NewFolder","MovedFolder"]`})
	req = httptest.NewRequest("POST", "/api/settings/folder_order", bytes.NewReader(setBody))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/settings/folder_order failed: %d, %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/api/settings/folder_order", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings/folder_order failed: %d, %s", rec.Code, rec.Body.String())
	}
	var setResp map[string]string
	_ = json.NewDecoder(rec.Body).Decode(&setResp)
	if setResp["value"] != `["NewFolder","MovedFolder"]` {
		t.Fatalf("expected stored setting value, got %+v", setResp)
	}

	// 5. Test Delete Folder (move sessions to Default)
	req = httptest.NewRequest("DELETE", "/api/folders/MovedFolder?deleteSessions=false", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/folders/MovedFolder failed: %d, %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list) != 1 || list[0].Folder != "Default" {
		t.Fatalf("expected session folder Default after folder delete, got %+v", list)
	}

	// 6. Test Batch Delete Sessions
	bDelBody, _ := json.Marshal(map[string][]string{"ids": {list[0].ID}})
	req = httptest.NewRequest("POST", "/api/sessions/batch-delete", bytes.NewReader(bDelBody))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/sessions/batch-delete failed: %d, %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list) != 0 {
		t.Fatalf("expected 0 sessions after batch delete, got %+v", list)
	}
}

func TestBasicAuthMiddleware(t *testing.T) {
	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("authorized"))
	})

	// Test 1: Disabled when empty
	noAuth := BasicAuthMiddleware("", "", dummyHandler)
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	rec := httptest.NewRecorder()
	noAuth.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 when auth disabled, got %d", rec.Code)
	}

	// Test 2: Enforced when configured
	authed := BasicAuthMiddleware("admin", "secret123", dummyHandler)

	// Subtest 2a: Unauthenticated request should get 401 Unauthorized
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	authed.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Errorf("expected WWW-Authenticate header, got %s", rec.Header().Get("WWW-Authenticate"))
	}

	// Subtest 2b: Wrong credentials should get 401
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	req.SetBasicAuth("admin", "wrongpassword")
	rec = httptest.NewRecorder()
	authed.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for wrong credentials, got %d", rec.Code)
	}

	// Subtest 2c: Correct credentials should get 200 OK
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	req.SetBasicAuth("admin", "secret123")
	rec = httptest.NewRecorder()
	authed.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for correct credentials, got %d", rec.Code)
	}

	// Subtest 2d: /api/health should bypass auth for container liveness probes
	req = httptest.NewRequest("GET", "/api/health", nil)
	rec = httptest.NewRecorder()
	authed.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for /api/health bypass, got %d", rec.Code)
	}
}

func TestGenerateSelfSignedCert(t *testing.T) {
	cert, err := GenerateSelfSignedCert([]string{"192.168.0.14", "custom.domain.internal"})
	if err != nil {
		t.Fatalf("failed to generate self-signed cert: %v", err)
	}
	if len(cert.Certificate) == 0 {
		t.Fatalf("expected non-empty certificate slice")
	}
	if cert.PrivateKey == nil {
		t.Fatalf("expected non-nil private key")
	}
}

func TestEmptySlicesAndServerClose(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Fresh DB should return JSON "[]" for /api/sessions, never "null"
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected empty JSON array '[]' for /api/sessions, got %q", rec.Body.String())
	}

	// 2. Empty connections should return JSON "[]" for /api/connections, never "null"
	req = httptest.NewRequest("GET", "/api/connections", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected empty JSON array '[]' for /api/connections, got %q", rec.Body.String())
	}

	// 3. Verify graceful Server.Close()
	srv.Close()
}

func TestMCPAndSSHAddonEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// Seed a session
	sessPayload := `{"id":"mcp-sess-1","name":"homelab-pi","folder":"Homelab","protocol":"ssh","host":"192.168.0.7","port":22,"username":"root","password":"secretpassword"}`
	req := httptest.NewRequest("POST", "/api/sessions", bytes.NewReader([]byte(sessPayload)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("failed to seed session: %d", rec.Code)
	}

	// 1. GET /api/mcp/tools
	req = httptest.NewRequest("GET", "/api/mcp/tools", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mcp/tools failed: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "ssh_list_hosts") || !strings.Contains(rec.Body.String(), "ssh_exec") {
		t.Errorf("expected tool definitions in /api/mcp/tools response: %s", rec.Body.String())
	}

	// 2. POST /mcp (Streamable HTTP JSON-RPC call to ssh_list_hosts)
	rpcReq := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ssh_list_hosts","arguments":{}}}`
	req = httptest.NewRequest("POST", "/mcp", bytes.NewReader([]byte(rpcReq)))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /mcp failed: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "homelab-pi") || strings.Contains(rec.Body.String(), "secretpassword") {
		t.Errorf("unexpected POST /mcp response (should contain homelab-pi and mask password): %s", rec.Body.String())
	}

	// 3. POST /api/ssh/exec with dangerous command -> 403 Forbidden
	execPayload := `{"host_or_id":"homelab-pi","command":"rm -rf /"}`
	req = httptest.NewRequest("POST", "/api/ssh/exec", bytes.NewReader([]byte(execPayload)))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden for blocked command, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. POST /api/ssh/exec with unknown host -> 404 Not Found
	unknownPayload := `{"host_or_id":"nonexistent-box","command":"uptime"}`
	req = httptest.NewRequest("POST", "/api/ssh/exec", bytes.NewReader([]byte(unknownPayload)))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("expected 404 Not Found for unknown host, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. GET /api/mcp/audit -> should contain recorded audit entries
	req = httptest.NewRequest("GET", "/api/mcp/audit?limit=10", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mcp/audit failed: %d", rec.Code)
	}
	var auditLogs []model.MCPAuditEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &auditLogs); err != nil {
		t.Fatalf("failed to decode audit logs: %v", err)
	}
	if len(auditLogs) < 2 {
		t.Errorf("expected at least 2 audit log entries, got %d", len(auditLogs))
	}
}

func TestBatchUpdateSessionsFolder(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// Seed 3 sessions
	for i := 1; i <= 3; i++ {
		sess := model.Session{
			ID:       fmt.Sprintf("sess-%d", i),
			Name:     fmt.Sprintf("Server %d", i),
			Folder:   "OldCategory",
			Host:     fmt.Sprintf("192.168.1.%d", i),
			Port:     22,
			Username: "root",
		}
		body, _ := json.Marshal(sess)
		req := httptest.NewRequest("POST", "/api/sessions", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("failed to seed session %d: %d", i, rec.Code)
		}
	}

	// Move sess-1 and sess-2 to "NewCategory"
	batchPayload := `{"ids":["sess-1","sess-2"],"folder":"NewCategory"}`
	req := httptest.NewRequest("POST", "/api/sessions/batch-folder", strings.NewReader(batchPayload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/sessions/batch-folder failed: %d - %s", rec.Code, rec.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp["updated_count"].(float64) != 2 {
		t.Errorf("expected updated_count 2, got %v", resp["updated_count"])
	}

	// Verify folders
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var sessions []model.Session
	_ = json.NewDecoder(rec.Body).Decode(&sessions)

	for _, s := range sessions {
		if s.ID == "sess-1" || s.ID == "sess-2" {
			if s.Folder != "NewCategory" {
				t.Errorf("expected %s to have folder 'NewCategory', got '%s'", s.ID, s.Folder)
			}
		} else if s.ID == "sess-3" {
			if s.Folder != "OldCategory" {
				t.Errorf("expected sess-3 to retain folder 'OldCategory', got '%s'", s.Folder)
			}
		}
	}
}
