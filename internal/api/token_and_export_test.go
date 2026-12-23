package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"binome/internal/export"
	"binome/internal/model"
)

func TestAuthMiddleware_TokenBypass(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// Create an admin token
	tok, rawToken, err := srv.db.CreateToken("Agent Alpha", []string{model.ScopeAdmin}, nil)
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	// Wrap dummy handler with AuthMiddleware that has strict basic auth configured
	authedMiddleware := AuthMiddleware("adminuser", "adminpass", srv.db, dummyHandler)

	// 1. Request with no auth -> 401
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	rec := httptest.NewRecorder()
	authedMiddleware.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for unauthenticated request, got %d", rec.Code)
	}

	// 2. Request with valid Bearer token -> 200 OK (Basic Auth bypassed!)
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	rec = httptest.NewRecorder()
	authedMiddleware.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for valid Bearer token, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Request with valid ?token= query param -> 200 OK
	req = httptest.NewRequest("GET", "/mcp/sse?token="+rawToken, nil)
	rec = httptest.NewRecorder()
	authedMiddleware.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for valid query token, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Request with invalid token -> 401
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	req.Header.Set("Authorization", "Bearer invalid_secret_token")
	rec = httptest.NewRecorder()
	authedMiddleware.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for invalid Bearer token, got %d", rec.Code)
	}

	// 5. Request to /api/health -> always 200 (whitelisted)
	req = httptest.NewRequest("GET", "/api/health", nil)
	rec = httptest.NewRecorder()
	authedMiddleware.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for /api/health probe, got %d", rec.Code)
	}

	// 6. Request with standard Basic Auth -> 200 OK
	req = httptest.NewRequest("GET", "/api/sessions", nil)
	req.SetBasicAuth("adminuser", "adminpass")
	rec = httptest.NewRecorder()
	authedMiddleware.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for valid Basic Auth, got %d", rec.Code)
	}

	_ = tok
}

func TestTokenAPIEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Create Token via POST /api/tokens
	payload := []byte(`{"name":"OpenCode Integration","permissions":["mcp:read","mcp:write"],"expires_in_days":30}`)
	req := httptest.NewRequest("POST", "/api/tokens", bytes.NewReader(payload))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/tokens failed: %d, %s", rec.Code, rec.Body.String())
	}

	var createResp tokenResponse
	if err := json.NewDecoder(rec.Body).Decode(&createResp); err != nil {
		t.Fatalf("failed to decode createResp: %v", err)
	}
	if createResp.Token.ID == "" || createResp.RawToken == "" {
		t.Fatalf("expected non-empty token and raw_token")
	}
	tokenID := createResp.Token.ID
	oldRawToken := createResp.RawToken

	// 2. List Tokens via GET /api/tokens
	req = httptest.NewRequest("GET", "/api/tokens", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/tokens failed: %d, %s", rec.Code, rec.Body.String())
	}
	var tokens []model.APIToken
	if err := json.NewDecoder(rec.Body).Decode(&tokens); err != nil {
		t.Fatalf("failed to decode tokens: %v", err)
	}
	if len(tokens) != 1 {
		t.Fatalf("expected 1 token in list, got %d", len(tokens))
	}

	// 3. Rotate Token via POST /api/tokens/{id}/rotate
	req = httptest.NewRequest("POST", "/api/tokens/"+tokenID+"/rotate", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/tokens/{id}/rotate failed: %d, %s", rec.Code, rec.Body.String())
	}
	var rotateResp tokenResponse
	if err := json.NewDecoder(rec.Body).Decode(&rotateResp); err != nil {
		t.Fatalf("failed to decode rotateResp: %v", err)
	}
	if rotateResp.RawToken == oldRawToken {
		t.Fatalf("expected rotated raw token to be different")
	}

	// 4. Delete Token via DELETE /api/tokens/{id}
	req = httptest.NewRequest("DELETE", "/api/tokens/"+tokenID, nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/tokens/{id} failed: %d, %s", rec.Code, rec.Body.String())
	}

	// Verify empty list
	req = httptest.NewRequest("GET", "/api/tokens", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var remaining []model.APIToken
	_ = json.NewDecoder(rec.Body).Decode(&remaining)
	if len(remaining) != 0 {
		t.Fatalf("expected 0 tokens after deletion, got %d", len(remaining))
	}
}

func TestExportAPIEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// Seed sessions
	sess1 := model.Session{
		ID:       "s1",
		Name:     "web-server",
		Folder:   "Production",
		Protocol: model.ProtocolSSH,
		Host:     "192.168.0.20",
		Port:     22,
		Username: "admin",
	}
	sess2 := model.Session{
		ID:       "s2",
		Name:     "backup-nas",
		Folder:   "Storage",
		Protocol: model.ProtocolSSH,
		Host:     "192.168.0.30",
		Port:     22,
		Username: "backup",
	}
	_ = srv.db.SaveSession(&sess1)
	_ = srv.db.SaveSession(&sess2)

	// 1. Export SSH Config
	req := httptest.NewRequest("GET", "/api/export/sshconfig", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/export/sshconfig failed: %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Host web-server") || !strings.Contains(body, "Host backup-nas") {
		t.Errorf("expected both hosts in sshconfig export: %s", body)
	}

	// 2. Export SSH Config with folder filter
	req = httptest.NewRequest("GET", "/api/export/sshconfig?folder=Production", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	body = rec.Body.String()
	if !strings.Contains(body, "Host web-server") || strings.Contains(body, "Host backup-nas") {
		t.Errorf("expected only Production folder in filtered export: %s", body)
	}

	// 3. Export MobaXterm .ini
	req = httptest.NewRequest("GET", "/api/export/mobaini", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/export/mobaini failed: %d", rec.Code)
	}
	mobaBody := rec.Body.String()
	if !strings.Contains(mobaBody, "[Bookmarks]") || !strings.Contains(mobaBody, "SubRep=Production") {
		t.Errorf("expected MobaXterm bookmark syntax: %s", mobaBody)
	}

	// 4. Export JSON Backup
	req = httptest.NewRequest("GET", "/api/export/json", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/export/json failed: %d", rec.Code)
	}
	var backup export.ExportMetadata
	if err := json.NewDecoder(rec.Body).Decode(&backup); err != nil {
		t.Fatalf("failed to decode json backup: %v", err)
	}
	if backup.Count != 2 {
		t.Errorf("expected count 2 in backup, got %d", backup.Count)
	}
}

func TestSSHMultiExecRESTEndpoint(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Missing command error
	req := httptest.NewRequest("POST", "/api/ssh/multi-exec", bytes.NewReader([]byte(`{"hosts":["nonexistent"]}`)))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for missing command, got %d", rec.Code)
	}

	// 2. Dangerous command blocked by guardrails
	req = httptest.NewRequest("POST", "/api/ssh/multi-exec", bytes.NewReader([]byte(`{"hosts":["rpi-gateway"],"command":"rm -rf /"}`)))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Errorf("expected error for dangerous command, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "guardrail blocked") {
		t.Errorf("expected guardrail blocked in response body, got: %s", rec.Body.String())
	}
}

func TestScopedTokenEnforcementCredentialMaskingAndCSRF(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// Seed a session with sensitive credentials.
	if err := srv.db.SaveSession(&model.Session{
		ID:         "sec-sess-1",
		Name:       "Prod-DB",
		Host:       "10.10.0.10",
		Port:       22,
		Username:   "postgres",
		Password:   "top-secret-db-pass",
		KeyContent: "-----BEGIN OPENSSH PRIVATE KEY-----\nsecretkey\n-----END OPENSSH PRIVATE KEY-----",
	}); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	_, readOnlyToken, err := srv.db.CreateToken("ReadOnlyAgent", []string{model.ScopeSessionsRead, model.ScopeMCPRead}, nil)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	handler := AuthMiddleware("admin", "adminpass123", srv.db, srv.Handler())

	// 1. GET /api/sessions with read-only token succeeds and masks credentials.
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	req.Header.Set("Authorization", "Bearer "+readOnlyToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/sessions with read token failed: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "top-secret-db-pass") || strings.Contains(rec.Body.String(), "secretkey") {
		t.Fatalf("credentials leaked in GET /api/sessions response: %s", rec.Body.String())
	}

	// 2. Read-only token MUST be blocked from /api/ssh/exec, session mutation, unstripped export, and MCP ssh_exec.
	for _, tc := range []struct {
		method, path, body string
		wantStatus         int
	}{
		{"POST", "/api/ssh/exec", `{"host_or_id":"Prod-DB","command":"id"}`, http.StatusForbidden},
		{"POST", "/api/sessions", `{"name":"x","host":"1.2.3.4"}`, http.StatusForbidden},
		{"DELETE", "/api/sessions/sec-sess-1", "", http.StatusForbidden},
		{"GET", "/api/export/json?strip_keys=false", "", http.StatusForbidden},
		{"GET", "/api/settings/auth_pass_hash", "", http.StatusForbidden},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+readOnlyToken)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.wantStatus {
			t.Errorf("%s %s with read-only token: expected %d, got %d (%s)", tc.method, tc.path, tc.wantStatus, w.Code, w.Body.String())
		}
	}

	// 3. MCP tools/call ssh_exec with read-only token must be rejected and audited as blocked.
	mcpReq := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ssh_exec","arguments":{"host_or_id":"Prod-DB","command":"whoami"}}}`))
	mcpReq.Header.Set("Authorization", "Bearer "+readOnlyToken)
	mcpRec := httptest.NewRecorder()
	handler.ServeHTTP(mcpRec, mcpReq)
	if !strings.Contains(mcpRec.Body.String(), "permission denied") {
		t.Fatalf("expected MCP ssh_exec with read-only token to be denied, got: %s", mcpRec.Body.String())
	}

	// 4. Cross-origin browser POST with Basic Auth must be rejected (CSRF protection).
	csrfReq := httptest.NewRequest("POST", "/api/sessions", strings.NewReader(`{"name":"evil","host":"1.2.3.4"}`))
	csrfReq.Host = "binome.local:8080"
	csrfReq.Header.Set("Origin", "https://evil.example.com")
	csrfReq.SetBasicAuth("admin", "adminpass123")
	csrfRec := httptest.NewRecorder()
	handler.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected cross-origin Basic-Auth POST to be rejected with 403, got %d", csrfRec.Code)
	}

	// 5. RedactQuery masks secrets while preserving non-secret parameters.
	redacted := RedactQuery("session_id=abc&token=mbw_tok_secret&password=p@ss&cols=120")
	if strings.Contains(redacted, "mbw_tok_secret") || strings.Contains(redacted, "p@ss") || !strings.Contains(redacted, "session_id=abc") {
		t.Fatalf("RedactQuery unexpected result: %q", redacted)
	}
}
