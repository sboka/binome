package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"binome/internal/db"
	"binome/internal/logging"
	mcp_pkg "binome/internal/mcp"
	"binome/internal/model"
	"binome/internal/parsers/mobaini"
	"binome/internal/parsers/sshconfig"
	sftp_pkg "binome/internal/sftp"
	"binome/internal/version"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Request body size limits to prevent memory exhaustion.
const (
	maxConfigImportBytes = 10 * 1024 * 1024  // 10 MiB for ssh_config / MobaXterm.ini imports
	maxSFTPWriteBytes    = 32 * 1024 * 1024  // 32 MiB for in-browser text editor saves
	maxSFTPUploadBytes   = 512 * 1024 * 1024 // 512 MiB for multipart SFTP file uploads
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		// Bearer/query-token callers present an explicit secret, so allow any origin;
		// browser-ambient sessions (Basic Auth / open) must come from the same origin.
		if p := model.PrincipalFrom(r.Context()); p != nil && !p.IsBrowserAmbient() {
			return true
		}
		return IsSameOrAllowedOrigin(r)
	},
	ReadBufferSize:  16384,
	WriteBufferSize: 16384,
}

type Server struct {
	db        *db.Store
	manager   *Manager
	rdpTokens *rdpTokenStore
	mcpServer *mcp_pkg.Server
	mux       *http.ServeMux
	fs        http.FileSystem
}

func NewServer(store *db.Store, staticFS http.FileSystem) *Server {
	s := &Server{
		db:        store,
		manager:   NewManager(),
		rdpTokens: newRDPTokenStore(),
		mcpServer: mcp_pkg.NewServer(store, mcp_pkg.Guardrails{
			BlockDangerous: true,
			ReadOnly:       false,
		}),
		mux: http.NewServeMux(),
		fs:  staticFS,
	}
	s.registerRoutes()
	return s
}

// SetMCPServer replaces the default MCP server instance (e.g. with custom guardrails).
func (s *Server) SetMCPServer(m *mcp_pkg.Server) {
	if s.mcpServer != nil && s.mcpServer != m {
		s.mcpServer.Close()
	}
	s.mcpServer = m
}

// MCPServer returns the active MCP server engine.
func (s *Server) MCPServer() *mcp_pkg.Server {
	return s.mcpServer
}

func (s *Server) Handler() http.Handler {
	return corsMiddleware(s.mux)
}

// Close gracefully closes all active SSH, SFTP, MCP pool, and WebSocket connections.
func (s *Server) Close() {
	if s.manager != nil {
		s.manager.CloseAll()
	}
	if s.mcpServer != nil {
		s.mcpServer.Close()
	}
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && IsSameOrAllowedOrigin(r) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		} else if origin == "" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		// Cross-site request forgery guard: if a browser-ambient session (Basic Auth or open)
		// sends a state-changing request from a foreign Origin, reject it. Explicit API token
		// callers and same-origin / CLI requests are unaffected.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && origin != "" {
			p := model.PrincipalFrom(r.Context())
			if p.IsBrowserAmbient() && !IsSameOrAllowedOrigin(r) {
				http.Error(w, "Forbidden: cross-origin state-changing request rejected", http.StatusForbidden)
				return
			}
		}

		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws/") || strings.HasPrefix(r.URL.Path, "/mcp") {
			logging.Debugf("[%s] %s %s", r.Method, r.URL.Path, RedactQuery(r.URL.RawQuery))
		}
		next.ServeHTTP(w, r)
	})
}

// auditAction records an administrative, session, SFTP, or terminal event in mcp_audit_logs.
func (s *Server) auditAction(r *http.Request, toolName, targetHost, sessionID, summary, status string, durationMs int64) {
	s.auditActionWithBytes(r, toolName, targetHost, sessionID, summary, status, durationMs, -1)
}

// auditActionWithBytes records an HTTP-triggered event with an explicit transferred byte count.
func (s *Server) auditActionWithBytes(r *http.Request, toolName, targetHost, sessionID, summary, status string, durationMs, bytes int64) {
	if s.db == nil {
		return
	}
	p := model.PrincipalFrom(r.Context())
	actor := "http"
	clientIP := ClientIPFromRequest(r)
	if p != nil {
		actor = p.Actor()
		if p.ClientIP != "" {
			clientIP = p.ClientIP
		}
	}
	_ = s.db.RecordAuditLog(model.MCPAuditEntry{
		Timestamp:  time.Now().UTC(),
		Transport:  "http",
		ToolName:   toolName,
		TargetHost: targetHost,
		SessionID:  sessionID,
		Summary:    summary,
		Status:     status,
		DurationMs: durationMs,
		Actor:      actor,
		ClientIP:   clientIP,
		Bytes:      bytes,
		ExitCode:   -1,
	})
}

func (s *Server) registerRoutes() {
	// Health & System
	s.mux.HandleFunc("GET /api/health", s.handleHealth)

	// Saved Sessions CRUD
	s.mux.HandleFunc("GET /api/sessions", s.handleListSessions)
	s.mux.HandleFunc("POST /api/sessions", s.handleSaveSession)
	s.mux.HandleFunc("DELETE /api/sessions/{id}", s.handleDeleteSession)
	s.mux.HandleFunc("POST /api/sessions/batch-delete", s.handleBatchDeleteSessions)

	// Folder & Organization Management
	s.mux.HandleFunc("POST /api/folders/rename", s.handleRenameFolder)
	s.mux.HandleFunc("DELETE /api/folders/{name}", s.handleDeleteFolder)
	s.mux.HandleFunc("POST /api/sessions/{id}/folder", s.handleUpdateSessionFolder)
	s.mux.HandleFunc("POST /api/sessions/batch-folder", s.handleBatchUpdateSessionsFolder)
	s.mux.HandleFunc("GET /api/settings/{key}", s.handleGetSetting)
	s.mux.HandleFunc("POST /api/settings/{key}", s.handleSetSetting)

	// Config Imports & Exports
	s.mux.HandleFunc("POST /api/import/sshconfig", s.handleImportSSHConfig)
	s.mux.HandleFunc("POST /api/import/mobaini", s.handleImportMobaIni)
	s.mux.HandleFunc("GET /api/export/sshconfig", s.handleExportSSHConfig)
	s.mux.HandleFunc("GET /api/export/mobaini", s.handleExportMobaIni)
	s.mux.HandleFunc("GET /api/export/json", s.handleExportJSON)

	// API & MCP Access Tokens
	s.mux.HandleFunc("GET /api/tokens", s.handleListTokens)
	s.mux.HandleFunc("POST /api/tokens", s.handleCreateToken)
	s.mux.HandleFunc("POST /api/tokens/{id}/rotate", s.handleRotateToken)
	s.mux.HandleFunc("DELETE /api/tokens/{id}", s.handleDeleteToken)

	// Admin Password & Known SSH Hosts (TOFU)
	s.mux.HandleFunc("POST /api/auth/password", s.handleChangePassword)
	s.mux.HandleFunc("GET /api/known-hosts", s.handleListKnownHosts)
	s.mux.HandleFunc("DELETE /api/known-hosts/{id}", s.handleDeleteKnownHost)
	s.mux.HandleFunc("POST /api/known-hosts/forget", s.handleForgetKnownHost)

	// Active Connections
	s.mux.HandleFunc("GET /api/connections", s.handleListConnections)

	// SFTP Operations (bound to active WebSocket terminal conn_id)
	s.mux.HandleFunc("GET /api/sftp/list", s.handleSFTPList)
	s.mux.HandleFunc("GET /api/sftp/read", s.handleSFTPRead)
	s.mux.HandleFunc("POST /api/sftp/write", s.handleSFTPWrite)
	s.mux.HandleFunc("POST /api/sftp/upload", s.handleSFTPUpload)
	s.mux.HandleFunc("GET /api/sftp/download", s.handleSFTPDownload)
	s.mux.HandleFunc("GET /api/sftp/download-zip", s.handleSFTPDownloadZip)
	s.mux.HandleFunc("POST /api/sftp/action", s.handleSFTPAction)

	// Stateless / Pooled Direct SSH & SFTP Addon Endpoints (by host_or_id)
	s.mux.HandleFunc("POST /api/ssh/exec", s.handleSSHExec)
	s.mux.HandleFunc("POST /api/ssh/multi-exec", s.handleSSHMultiExec)
	s.mux.HandleFunc("GET /api/ssh/telemetry", s.handleSSHGetTelemetry)
	s.mux.HandleFunc("GET /api/ssh/sftp/list", s.handleSSHSFTPList)
	s.mux.HandleFunc("GET /api/ssh/sftp/read", s.handleSSHSFTPRead)
	s.mux.HandleFunc("POST /api/ssh/sftp/write", s.handleSSHSFTPWrite)
	s.mux.HandleFunc("POST /api/ssh/sftp/upload", s.handleSSHSFTPUpload)
	s.mux.HandleFunc("GET /api/ssh/sftp/download", s.handleSSHSFTPDownload)
	s.mux.HandleFunc("POST /api/ssh/sftp/transfer", s.handleSSHSFTPTransfer)
	s.mux.HandleFunc("POST /api/ssh/sftp/action", s.handleSSHSFTPAction)

	// MCP Protocol Endpoints (HTTP+SSE and Streamable HTTP) & Audit API
	s.mux.HandleFunc("GET /mcp/sse", s.handleMCPSSE)
	s.mux.HandleFunc("POST /mcp/message", s.handleMCPMessage)
	s.mux.HandleFunc("POST /mcp", s.handleMCPMessage)
	s.mux.HandleFunc("GET /api/mcp/tools", s.handleMCPListTools)
	s.mux.HandleFunc("GET /api/mcp/audit", s.handleMCPAuditLogs)

	// WebSocket Terminal & In-Browser RDP (RDCleanPath) Sessions
	s.mux.HandleFunc("/ws/terminal", s.handleWSTerminal)
	s.mux.HandleFunc("POST /api/rdp/{id}/token", s.handleRDPToken)
	s.mux.HandleFunc("/ws/rdp/{id}", s.handleWSRDP)

	// Static Web Assets / SPA fallback
	if s.fs != nil {
		fileServer := http.FileServer(s.fs)
		s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws/") || strings.HasPrefix(r.URL.Path, "/mcp") {
				http.NotFound(w, r)
				return
			}
			// Attempt to open requested file
			f, err := s.fs.Open(r.URL.Path)
			if err == nil {
				_ = f.Close()
				fileServer.ServeHTTP(w, r)
				return
			}
			// Fallback to index.html for SPA router
			r.URL.Path = "/"
			fileServer.ServeHTTP(w, r)
		})
	}
}

// ---------------------- Health Handler ----------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":  "ok",
		"app":     "Binôme Native",
		"version": version.Version,
		"commit":  version.Commit,
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

// ---------------------- Session Handlers ----------------------

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSessionsRead, model.ScopeMCPRead) {
		return
	}
	sessions, err := s.db.GetAllSessions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MaskAll(sessions))
}

func (s *Server) handleSaveSession(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	var req struct {
		model.Session
		SourceID string `json:"source_id,omitempty"` // Optional: copy masked credentials from this session ID when cloning
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	sess := req.Session
	if sess.Name == "" || sess.Host == "" {
		writeError(w, http.StatusBadRequest, "Session name and host are required")
		return
	}
	if sess.Protocol == "" {
		sess.Protocol = model.ProtocolSSH
	}
	if sess.Port == 0 {
		switch sess.Protocol {
		case model.ProtocolRDP:
			sess.Port = 3389
		case model.ProtocolVNC:
			sess.Port = 5900
		default:
			sess.Port = 22
		}
	}

	if sess.ID == "" {
		sess.ID = uuid.New().String()
	}

	// When cloning a session from the UI, the frontend only has masked credential placeholders;
	// if source_id is provided and the new session still has placeholders, copy the decrypted
	// credentials from the source session on the server side.
	if req.SourceID != "" && (model.IsMaskedPlaceholder(sess.Password) || model.IsMaskedPlaceholder(sess.KeyContent) || model.IsMaskedPlaceholder(sess.Passphrase)) {
		if src, err := s.db.GetSession(req.SourceID); err == nil && src != nil {
			if model.IsMaskedPlaceholder(sess.Password) {
				sess.Password = src.Password
			}
			if model.IsMaskedPlaceholder(sess.KeyContent) {
				sess.KeyContent = src.KeyContent
			}
			if model.IsMaskedPlaceholder(sess.Passphrase) {
				sess.Passphrase = src.Passphrase
			}
		}
	}

	if err := s.db.SaveSession(&sess); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditAction(r, "session.save", fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port), sess.ID, fmt.Sprintf("folder=%q auth=%s", sess.Folder, sess.AuthType), "ok", 0)
	writeJSON(w, http.StatusOK, sess.Masked())
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "Missing session ID")
		return
	}
	if err := s.db.DeleteSession(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditAction(r, "session.delete", id, id, "deleted session", "ok", 0)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "id": id})
}

func (s *Server) handleBatchDeleteSessions(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if len(req.IDs) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok", "deleted_count": 0})
		return
	}
	if err := s.db.DeleteSessions(req.IDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditAction(r, "session.batch_delete", "batch", "", fmt.Sprintf("deleted %d session(s)", len(req.IDs)), "ok", 0)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":        "deleted",
		"deleted_count": len(req.IDs),
		"ids":           req.IDs,
	})
}

// ---------------------- Folder & Settings Handlers ----------------------

func (s *Server) handleRenameFolder(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	var req struct {
		OldName string `json:"old_name"`
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if req.OldName == "" || req.NewName == "" {
		writeError(w, http.StatusBadRequest, "Both old_name and new_name are required")
		return
	}
	if err := s.db.RenameFolder(req.OldName, req.NewName); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditAction(r, "folder.rename", req.OldName, "", fmt.Sprintf("%q -> %q", req.OldName, req.NewName), "ok", 0)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "old_name": req.OldName, "new_name": req.NewName})
}

func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	name := r.PathValue("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "Missing folder name")
		return
	}
	deleteSessions := r.URL.Query().Get("deleteSessions") == "true"
	if err := s.db.DeleteFolder(name, deleteSessions); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditAction(r, "folder.delete", name, "", fmt.Sprintf("delete_sessions=%v", deleteSessions), "ok", 0)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":         "deleted",
		"folder":         name,
		"deleteSessions": deleteSessions,
	})
}

func (s *Server) handleUpdateSessionFolder(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "Missing session ID")
		return
	}
	var req struct {
		Folder string `json:"folder"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if err := s.db.UpdateSessionFolder(id, req.Folder); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "id": id, "folder": req.Folder})
}

func (s *Server) handleBatchUpdateSessionsFolder(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	var req struct {
		IDs    []string `json:"ids"`
		Folder string   `json:"folder"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if len(req.IDs) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok", "updated_count": 0})
		return
	}
	if err := s.db.UpdateSessionsFolder(req.IDs, req.Folder); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":        "ok",
		"updated_count": len(req.IDs),
		"folder":        req.Folder,
		"ids":           req.IDs,
	})
}

func isInternalSettingKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return k == "crypto_canary" || strings.HasPrefix(k, "auth_") || strings.HasPrefix(k, "migration_")
}

func (s *Server) handleGetSetting(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSessionsRead, model.ScopeMCPRead) {
		return
	}
	key := r.PathValue("key")
	if key == "" {
		writeError(w, http.StatusBadRequest, "Missing key parameter")
		return
	}
	if isInternalSettingKey(key) {
		writeError(w, http.StatusForbidden, "Setting key is reserved")
		return
	}
	val, err := s.db.GetSetting(key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"key": key, "value": val})
}

func (s *Server) handleSetSetting(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	key := r.PathValue("key")
	if key == "" {
		writeError(w, http.StatusBadRequest, "Missing key parameter")
		return
	}
	if isInternalSettingKey(key) {
		writeError(w, http.StatusForbidden, "Setting key is reserved")
		return
	}
	var req struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if err := s.db.SetSetting(key, req.Value); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "key": key})
}

// ---------------------- Config Import Handlers ----------------------

func (s *Server) handleImportSSHConfig(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxConfigImportBytes)
	var content string
	// Check if file was uploaded via multipart/form-data
	if file, _, err := r.FormFile("file"); err == nil {
		defer file.Close()
		buf, _ := io.ReadAll(io.LimitReader(file, maxConfigImportBytes))
		content = string(buf)
	} else {
		// Read raw request body
		buf, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Failed to read request body")
			return
		}
		content = string(buf)
	}

	if strings.TrimSpace(content) == "" {
		writeError(w, http.StatusBadRequest, "Empty SSH config content")
		return
	}

	sessions, err := sshconfig.Parse(strings.NewReader(content))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Failed to parse SSH config: %v", err))
		return
	}

	// Attach optional default key if uploaded
	var defaultKey string
	if keyFile, _, err := r.FormFile("key"); err == nil {
		defer keyFile.Close()
		kBuf, _ := io.ReadAll(io.LimitReader(keyFile, maxConfigImportBytes))
		defaultKey = string(kBuf)
	} else if kVal := r.FormValue("key_content"); kVal != "" {
		defaultKey = kVal
	}
	if defaultKey != "" {
		for i := range sessions {
			if sessions[i].KeyContent == "" {
				sessions[i].KeyContent = defaultKey
			}
		}
	}

	count, err := s.db.ImportSessions(sessions)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to store sessions: %v", err))
		return
	}
	s.auditAction(r, "import.sshconfig", "ssh_config", "", fmt.Sprintf("imported %d session(s)", count), "ok", 0)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"imported_count": count,
		"sessions":       model.MaskAll(sessions),
	})
}

func (s *Server) handleImportMobaIni(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsWrite) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxConfigImportBytes)
	var content string
	if file, _, err := r.FormFile("file"); err == nil {
		defer file.Close()
		buf, _ := io.ReadAll(io.LimitReader(file, maxConfigImportBytes))
		content = string(buf)
	} else {
		buf, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Failed to read request body")
			return
		}
		content = string(buf)
	}

	if strings.TrimSpace(content) == "" {
		writeError(w, http.StatusBadRequest, "Empty MobaXterm.ini content")
		return
	}

	sessions, err := mobaini.Parse(strings.NewReader(content))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Failed to parse MobaXterm.ini: %v", err))
		return
	}

	var defaultKey string
	if keyFile, _, err := r.FormFile("key"); err == nil {
		defer keyFile.Close()
		kBuf, _ := io.ReadAll(io.LimitReader(keyFile, maxConfigImportBytes))
		defaultKey = string(kBuf)
	} else if kVal := r.FormValue("key_content"); kVal != "" {
		defaultKey = kVal
	}
	if defaultKey != "" {
		for i := range sessions {
			if sessions[i].KeyContent == "" {
				sessions[i].KeyContent = defaultKey
			}
		}
	}

	count, err := s.db.ImportSessions(sessions)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to store sessions: %v", err))
		return
	}
	s.auditAction(r, "import.mobaini", "MobaXterm.ini", "", fmt.Sprintf("imported %d session(s)", count), "ok", 0)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"imported_count": count,
		"sessions":       model.MaskAll(sessions),
	})
}

// ---------------------- Active Connections ----------------------

func (s *Server) handleListConnections(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSessionsRead, model.ScopeMCPRead) {
		return
	}
	// List active connections summary (with credentials masked)
	s.manager.mu.RLock()
	defer s.manager.mu.RUnlock()

	type connSummary struct {
		ID         string              `json:"id"`
		Session    model.Session       `json:"session"`
		CurrentDir string              `json:"current_dir"`
		CreatedAt  time.Time           `json:"created_at"`
		Metrics    model.HostTelemetry `json:"metrics"`
	}

	list := make([]connSummary, 0)
	for _, c := range s.manager.connections {
		var masked model.Session
		if c.Session != nil {
			masked = c.Session.Masked()
		}
		list = append(list, connSummary{
			ID:         c.ID,
			Session:    masked,
			CurrentDir: c.CurrentDir,
			CreatedAt:  c.CreatedAt,
			Metrics:    c.LastMetrics,
		})
	}
	writeJSON(w, http.StatusOK, list)
}

// ---------------------- SFTP Handlers ----------------------

func (s *Server) getSFTP(r *http.Request) (*sftp_pkg.Service, error) {
	connID := r.URL.Query().Get("conn_id")
	if connID == "" {
		connID = r.FormValue("conn_id")
	}
	if connID == "" {
		return nil, fmt.Errorf("missing conn_id")
	}
	conn, ok := s.manager.Get(connID)
	if !ok || conn == nil || conn.SFTP == nil {
		return nil, fmt.Errorf("active SFTP connection not found for conn_id: %s", connID)
	}
	return conn.SFTP, nil
}

func (s *Server) handleSFTPList(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPRead, model.ScopeMCPRead) {
		return
	}
	svc, err := s.getSFTP(r)
	if err != nil {
		logging.Warnf("[SFTP] getSFTP error: %v", err)
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	dirPath := r.URL.Query().Get("path")
	if dirPath == "" {
		dirPath = "."
	}

	entries, err := svc.List(dirPath)
	if err != nil {
		logging.Warnf("[SFTP] ReadDir error for path %q: %v", dirPath, err)
		status := http.StatusInternalServerError
		code := "INTERNAL_ERROR"
		errStr := strings.ToLower(err.Error())
		if os.IsPermission(err) || strings.Contains(errStr, "permission denied") {
			status = http.StatusForbidden
			code = "PERMISSION_DENIED"
		}
		writeJSON(w, status, map[string]interface{}{
			"error": err.Error(),
			"code":  code,
			"path":  dirPath,
		})
		return
	}

	resolvedPath := dirPath
	if resolvedPath == "." || resolvedPath == "" {
		if p, err := svc.Getwd(); err == nil && p != "" {
			resolvedPath = p
		}
	} else if canon, err := svc.RealPath(dirPath); err == nil && canon != "" {
		resolvedPath = canon
	}

	if entries == nil {
		entries = make([]sftp_pkg.FileEntry, 0)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"path":    resolvedPath,
		"entries": entries,
	})
}

func (s *Server) handleSFTPRead(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPRead, model.ScopeMCPRead) {
		return
	}
	svc, err := s.getSFTP(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	filePath := r.URL.Query().Get("path")
	if filePath == "" {
		writeError(w, http.StatusBadRequest, "Missing path parameter")
		return
	}

	content, err := svc.ReadFile(filePath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func (s *Server) handleSFTPWrite(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPWrite, model.ScopeMCPWrite) {
		return
	}
	svc, err := s.getSFTP(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	filePath := r.URL.Query().Get("path")
	if filePath == "" {
		writeError(w, http.StatusBadRequest, "Missing path parameter")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxSFTPWriteBytes)
	content, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Failed to read content body: "+err.Error())
		return
	}

	if err := svc.WriteFile(filePath, content); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditAction(r, "sftp.write", r.URL.Query().Get("conn_id"), "", fmt.Sprintf("write %s (%d bytes)", filePath, len(content)), "ok", 0)
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": "saved", "path": filePath, "size": len(content)})
}

func (s *Server) handleSFTPUpload(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPWrite, model.ScopeMCPWrite) {
		return
	}
	svc, err := s.getSFTP(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	targetDir := r.URL.Query().Get("path")
	if targetDir == "" {
		targetDir = "."
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxSFTPUploadBytes)
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "Failed to get uploaded file: "+err.Error())
		return
	}
	defer file.Close()

	safeName := clientUploadFileName(header.Filename)
	destPath := joinRemotePath(targetDir, safeName)
	if err := svc.Upload(destPath, file); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Upload failed: %v", err))
		return
	}
	s.auditAction(r, "sftp.upload", r.URL.Query().Get("conn_id"), "", fmt.Sprintf("upload %s (%d bytes)", destPath, header.Size), "ok", 0)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":   "uploaded",
		"filename": safeName,
		"path":     destPath,
		"size":     header.Size,
	})
}

func (s *Server) handleSFTPDownload(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPRead, model.ScopeMCPRead) {
		return
	}
	svc, err := s.getSFTP(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	filePath := r.URL.Query().Get("path")
	if filePath == "" {
		writeError(w, http.StatusBadRequest, "Missing path parameter")
		return
	}

	fileName := remoteBaseName(filePath)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	w.Header().Set("Content-Type", "application/octet-stream")

	if err := svc.Download(filePath, w); err != nil {
		logging.Warnf("Download error for %s: %v", filePath, err)
	}
}

func (s *Server) handleSFTPDownloadZip(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPRead, model.ScopeMCPRead) {
		return
	}
	svc, err := s.getSFTP(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	remoteDir := r.URL.Query().Get("path")
	if remoteDir == "" {
		writeError(w, http.StatusBadRequest, "Missing path parameter")
		return
	}

	zipName := remoteBaseName(remoteDir) + ".zip"
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", zipName))
	w.Header().Set("Content-Type", "application/zip")

	if err := svc.DownloadZip(remoteDir, w); err != nil {
		logging.Warnf("Zip download error for %s: %v", remoteDir, err)
	}
}

func (s *Server) handleSFTPAction(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPWrite, model.ScopeMCPWrite) {
		return
	}
	var req struct {
		ConnID  string `json:"conn_id"`
		Action  string `json:"action"` // mkdir, remove, rename, chmod
		Path    string `json:"path"`
		NewPath string `json:"new_path"`
		Mode    string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	conn, ok := s.manager.Get(req.ConnID)
	if !ok || conn == nil || conn.SFTP == nil {
		writeError(w, http.StatusNotFound, "Active SFTP session not found")
		return
	}

	switch req.Action {
	case "mkdir":
		if err := conn.SFTP.Mkdir(req.Path); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	case "remove":
		if err := conn.SFTP.Remove(req.Path); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	case "rename":
		if err := conn.SFTP.Rename(req.Path, req.NewPath); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	case "chmod":
		modeVal, err := strconv.ParseUint(req.Mode, 8, 32)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid octal mode: "+req.Mode)
			return
		}
		if err := conn.SFTP.Chmod(req.Path, os.FileMode(modeVal)); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "Unknown action: "+req.Action)
		return
	}
	s.auditAction(r, "sftp."+req.Action, req.ConnID, "", req.Path, "ok", 0)

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "action": req.Action})
}

// ---------------------- WebSocket Terminal Handler ----------------------

type wsControlMessage struct {
	Type string `json:"type"` // resize, input, ping, set_cwd
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
	Data string `json:"data"`
	Path string `json:"path"`
}

func (s *Server) handleWSTerminal(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSSHExec, model.ScopeMCPWrite) {
		return
	}
	q := r.URL.Query()
	cols, _ := strconv.Atoi(q.Get("cols"))
	rows, _ := strconv.Atoi(q.Get("rows"))
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 35
	}

	// Resolve session configuration
	var sess *model.Session
	sessionID := q.Get("session_id")
	if sessionID != "" {
		var err error
		sess, err = s.db.GetSession(sessionID)
		if err != nil {
			http.Error(w, "Session not found: "+err.Error(), http.StatusNotFound)
			return
		}
	} else {
		// Ad-hoc connection parameters (restricted to admin / UI users; scoped tokens may only
		// connect to saved sessions so a leaked token cannot be used to pivot to arbitrary hosts).
		if !RequireScope(w, r, model.ScopeAdmin) {
			return
		}
		host := q.Get("host")
		if host == "" {
			http.Error(w, "Missing host parameter", http.StatusBadRequest)
			return
		}
		port, _ := strconv.Atoi(q.Get("port"))
		if port == 0 {
			port = 22
		}
		username := q.Get("user")
		if username == "" {
			username = "root"
		}
		sess = &model.Session{
			Host:     host,
			Port:     port,
			Username: username,
			Password: q.Get("password"),
			Protocol: model.ProtocolSSH,
		}
	}

	// Upgrade HTTP to WebSocket
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		logging.Warnf("WS upgrade error: %v", err)
		return
	}
	defer ws.Close()

	// Create active unified SSH connection
	connectStart := time.Now()
	targetHost := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)
	activeConn, err := s.manager.Create(sess, cols, rows)
	if err != nil {
		s.auditAction(r, "terminal.connect", targetHost, sess.ID, err.Error(), "error", time.Since(connectStart).Milliseconds())
		_ = ws.WriteJSON(map[string]interface{}{
			"type":  "error",
			"error": fmt.Sprintf("SSH connection failed: %v", err),
		})
		return
	}
	s.auditAction(r, "terminal.connect", targetHost, sess.ID, fmt.Sprintf("conn_id=%s user=%s", activeConn.ID, sess.Username), "ok", time.Since(connectStart).Milliseconds())
	defer func() {
		s.manager.Remove(activeConn.ID)
		s.auditAction(r, "terminal.disconnect", targetHost, sess.ID, "conn_id="+activeConn.ID, "ok", time.Since(connectStart).Milliseconds())
	}()

	activeConn.SetWS(ws)

	// Send initial handshake packet (credentials masked)
	var maskedSess model.Session
	if activeConn.Session != nil {
		maskedSess = activeConn.Session.Masked()
	}
	_ = activeConn.WriteWSJSON(map[string]interface{}{
		"type":    "init",
		"conn_id": activeConn.ID,
		"cwd":     activeConn.CurrentDir,
		"session": maskedSess,
	})

	// Background worker: stream remote SSH terminal stdout to WebSocket binary messages
	go func() {
		writer := &wsWriter{conn: activeConn}
		_ = activeConn.Terminal.StreamOutput(writer)
		_ = ws.Close()
	}()

	// Read loop: incoming WebSocket messages from client
	for {
		msgType, payload, err := ws.ReadMessage()
		if err != nil {
			break
		}

		if msgType == websocket.BinaryMessage {
			// Raw keystrokes from xterm.js
			_, _ = activeConn.Terminal.Write(payload)
			if bytes.Contains(payload, []byte{'\r'}) || bytes.Contains(payload, []byte{'\n'}) {
				activeConn.TriggerCWDProbe()
			}
		} else if msgType == websocket.TextMessage {
			var ctrl wsControlMessage
			if err := json.Unmarshal(payload, &ctrl); err != nil {
				// Fallback: send as raw text keystroke
				_, _ = activeConn.Terminal.Write(payload)
				if bytes.Contains(payload, []byte{'\r'}) || bytes.Contains(payload, []byte{'\n'}) {
					activeConn.TriggerCWDProbe()
				}
				continue
			}

			switch ctrl.Type {
			case "resize":
				if ctrl.Cols > 0 && ctrl.Rows > 0 {
					_ = activeConn.Terminal.Resize(ctrl.Cols, ctrl.Rows)
				}
			case "input":
				_, _ = activeConn.Terminal.Write([]byte(ctrl.Data))
				if strings.Contains(ctrl.Data, "\r") || strings.Contains(ctrl.Data, "\n") {
					activeConn.TriggerCWDProbe()
				}
			case "ping":
				_ = activeConn.WriteWSJSON(map[string]string{"type": "pong"})
			case "set_cwd":
				activeConn.mu.Lock()
				activeConn.CurrentDir = ctrl.Path
				activeConn.mu.Unlock()
			}
		}
	}
}

// ---------------------- MCP & Direct SSH/SFTP Addon Handlers ----------------------

func (s *Server) handleMCPSSE(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeMCPRead, model.ScopeMCPWrite, model.ScopeSessionsRead, model.ScopeSFTPRead, model.ScopeSFTPWrite, model.ScopeSSHExec) {
		return
	}
	s.mcpServer.HandleSSE(w, r)
}

func (s *Server) handleMCPMessage(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeMCPRead, model.ScopeMCPWrite, model.ScopeSessionsRead, model.ScopeSFTPRead, model.ScopeSFTPWrite, model.ScopeSSHExec) {
		return
	}
	s.mcpServer.HandleMessage(w, r)
}

func (s *Server) handleMCPListTools(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeMCPRead, model.ScopeSessionsRead) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"server":     "binome-mcp",
		"version":    version.Version,
		"transports": []string{"stdio", "sse (/mcp/sse)", "http (/mcp)"},
		"guardrails": map[string]bool{
			"block_dangerous": s.mcpServer.GuardrailsConfig().BlockDangerous,
			"read_only":       s.mcpServer.GuardrailsConfig().ReadOnly,
		},
		"tools": s.mcpServer.Tools(),
	})
}

func (s *Server) handleMCPAuditLogs(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeAuditRead, model.ScopeMCPRead) {
		return
	}
	limit := 100
	if lStr := r.URL.Query().Get("limit"); lStr != "" {
		if parsed, err := strconv.Atoi(lStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	logs, err := s.db.GetAuditLogs(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) writeToolError(w http.ResponseWriter, err error) {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "guardrail blocked") || strings.Contains(msg, "permission denied"):
		writeError(w, http.StatusForbidden, msg)
	case strings.Contains(msg, "no saved session found") || strings.Contains(msg, "missing path"):
		writeError(w, http.StatusNotFound, msg)
	case strings.Contains(msg, "file already exists"):
		writeError(w, http.StatusConflict, msg)
	case strings.Contains(msg, "size limit exceeded"):
		writeError(w, http.StatusRequestEntityTooLarge, msg)
	case strings.Contains(msg, "is required") || strings.Contains(msg, "cannot be empty") || strings.Contains(msg, "unsupported action") || strings.Contains(msg, "invalid octal mode") || strings.Contains(msg, "is a directory"):
		writeError(w, http.StatusBadRequest, msg)
	default:
		writeError(w, http.StatusInternalServerError, msg)
	}
}

func (s *Server) handleSSHExec(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSSHExec, model.ScopeMCPWrite) {
		return
	}
	var req struct {
		HostOrID       string `json:"host_or_id"`
		Command        string `json:"command"`
		CWD            string `json:"cwd"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if strings.TrimSpace(req.HostOrID) == "" || strings.TrimSpace(req.Command) == "" {
		writeError(w, http.StatusBadRequest, "host_or_id and command are required")
		return
	}

	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_exec", map[string]interface{}{
		"host_or_id":      req.HostOrID,
		"command":         req.Command,
		"cwd":             req.CWD,
		"timeout_seconds": req.TimeoutSeconds,
	})
	if err != nil && res == nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSSHMultiExec(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSSHExec, model.ScopeMCPWrite) {
		return
	}

	var req map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	cmd, _ := req["command"].(string)
	if strings.TrimSpace(cmd) == "" {
		writeError(w, http.StatusBadRequest, "command is required")
		return
	}

	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_multi_exec", req)
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSSHGetTelemetry(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSessionsRead, model.ScopeMCPRead) {
		return
	}
	hostOrID := strings.TrimSpace(r.URL.Query().Get("host"))
	if hostOrID == "" {
		hostOrID = strings.TrimSpace(r.URL.Query().Get("host_or_id"))
	}
	if hostOrID == "" {
		writeError(w, http.StatusBadRequest, "host query parameter is required")
		return
	}

	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_get_telemetry", map[string]interface{}{
		"host_or_id": hostOrID,
	})
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSSHSFTPList(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPRead, model.ScopeMCPRead) {
		return
	}
	hostOrID := strings.TrimSpace(r.URL.Query().Get("host"))
	if hostOrID == "" {
		hostOrID = strings.TrimSpace(r.URL.Query().Get("host_or_id"))
	}
	if hostOrID == "" {
		writeError(w, http.StatusBadRequest, "host query parameter is required")
		return
	}
	dirPath := r.URL.Query().Get("path")
	if dirPath == "" {
		dirPath = "."
	}

	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_list_dir", map[string]interface{}{
		"host_or_id": hostOrID,
		"path":       dirPath,
	})
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSSHSFTPRead(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPRead, model.ScopeMCPRead) {
		return
	}
	hostOrID := strings.TrimSpace(r.URL.Query().Get("host"))
	if hostOrID == "" {
		hostOrID = strings.TrimSpace(r.URL.Query().Get("host_or_id"))
	}
	filePath := strings.TrimSpace(r.URL.Query().Get("path"))
	if hostOrID == "" || filePath == "" {
		writeError(w, http.StatusBadRequest, "host and path query parameters are required")
		return
	}
	offsetParam := strings.TrimSpace(r.URL.Query().Get("offset"))
	lengthParam := strings.TrimSpace(r.URL.Query().Get("length"))
	offsetVal := int64(0)
	lengthVal := int64(0)
	if offsetParam != "" {
		v, perr := strconv.ParseInt(offsetParam, 10, 64)
		if perr != nil || v < 0 {
			writeError(w, http.StatusBadRequest, "invalid offset")
			return
		}
		offsetVal = v
	}
	if lengthParam != "" {
		v, perr := strconv.ParseInt(lengthParam, 10, 64)
		if perr != nil || v < 0 {
			writeError(w, http.StatusBadRequest, "invalid length")
			return
		}
		lengthVal = v
	}

	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_read_file", map[string]interface{}{
		"host_or_id": hostOrID,
		"path":       filePath,
		"offset":     offsetVal,
		"length":     lengthVal,
	})
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSSHSFTPWrite(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPWrite, model.ScopeMCPWrite) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSFTPWriteBytes)
	var req struct {
		HostOrID string `json:"host_or_id"`
		Path     string `json:"path"`
		Content  string `json:"content"`
		Backup   *bool  `json:"backup"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if strings.TrimSpace(req.HostOrID) == "" || strings.TrimSpace(req.Path) == "" {
		writeError(w, http.StatusBadRequest, "host_or_id and path are required")
		return
	}
	backup := true
	if req.Backup != nil {
		backup = *req.Backup
	}

	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_write_file", map[string]interface{}{
		"host_or_id": req.HostOrID,
		"path":       req.Path,
		"content":    req.Content,
		"backup":     backup,
	})
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSSHSFTPAction(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPWrite, model.ScopeMCPWrite) {
		return
	}
	var req struct {
		HostOrID string `json:"host_or_id"`
		Action   string `json:"action"`
		Path     string `json:"path"`
		NewPath  string `json:"new_path"`
		Mode     string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if strings.TrimSpace(req.HostOrID) == "" || strings.TrimSpace(req.Action) == "" || strings.TrimSpace(req.Path) == "" {
		writeError(w, http.StatusBadRequest, "host_or_id, action, and path are required")
		return
	}

	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_file_action", map[string]interface{}{
		"host_or_id": req.HostOrID,
		"action":     req.Action,
		"path":       req.Path,
		"new_path":   req.NewPath,
		"mode":       req.Mode,
	})
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func hasWindowsDrivePrefix(p string) bool {
	isAlpha := func(b byte) bool { return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') }
	if len(p) >= 2 && isAlpha(p[0]) && p[1] == ':' && (len(p) == 2 || p[2] == '\\' || p[2] == '/') {
		return true
	}
	if len(p) >= 3 && p[0] == '/' && isAlpha(p[1]) && p[2] == ':' && (len(p) == 3 || p[3] == '\\' || p[3] == '/') {
		return true
	}
	return false
}

// clientUploadFileName extracts only the leaf filename from a client-supplied upload
// filename regardless of whether the client sent POSIX '/' or Windows '\' separators.
func clientUploadFileName(name string) string {
	trimmed := strings.TrimSpace(name)
	if idx := strings.LastIndexAny(trimmed, `/\`); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "upload.bin"
	}
	return trimmed
}

// remoteBaseName returns the leaf filename for a remote SFTP path, preserving POSIX
// filenames verbatim while normalizing Windows drive-letter paths on Linux servers.
func remoteBaseName(p string) string {
	trimmed := strings.TrimSpace(p)
	if hasWindowsDrivePrefix(trimmed) {
		trimmed = strings.ReplaceAll(trimmed, `\`, "/")
	}
	base := path.Base(trimmed)
	if base == "" || base == "/" || base == "." {
		return "download"
	}
	return base
}

// joinRemotePath joins a remote directory and leaf filename cleanly for both POSIX
// and Windows drive-letter remote directories.
func joinRemotePath(dir, name string) string {
	if hasWindowsDrivePrefix(dir) {
		return path.Join(strings.ReplaceAll(dir, `\`, "/"), name)
	}
	return path.Join(dir, name)
}

func queryBoolParam(r *http.Request, key string, def bool) bool {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return def
	}
	return strings.EqualFold(raw, "true") || raw == "1" || strings.EqualFold(raw, "yes")
}

// handleSSHSFTPUpload streams a binary upload directly from an HTTP client (multipart/form-data
// or raw request body) to a managed SSH host via SFTP with SHA-256 verification and atomic replacement.
func (s *Server) handleSSHSFTPUpload(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPWrite, model.ScopeMCPWrite) {
		return
	}
	if err := s.mcpServer.GuardrailsConfig().ValidateWrite("ssh_upload_file"); err != nil {
		s.writeToolError(w, err)
		return
	}

	q := r.URL.Query()
	hostOrID := strings.TrimSpace(q.Get("host_or_id"))
	if hostOrID == "" {
		hostOrID = strings.TrimSpace(q.Get("host"))
	}
	remotePath := strings.TrimSpace(q.Get("remote_path"))
	if remotePath == "" {
		remotePath = strings.TrimSpace(q.Get("path"))
	}
	overwrite := queryBoolParam(r, "overwrite", false)
	backup := queryBoolParam(r, "backup", true)
	createDirs := queryBoolParam(r, "create_dirs", true)
	modeStr := strings.TrimSpace(q.Get("mode"))

	var (
		reader    io.Reader
		closeBody func()
		fileName  string
	)
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/form-data") {
		mr, err := r.MultipartReader()
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid multipart upload: "+err.Error())
			return
		}
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				writeError(w, http.StatusBadRequest, "Failed reading multipart stream: "+err.Error())
				return
			}
			name := part.FormName()
			if name == "file" {
				reader = part
				fileName = part.FileName()
				closeBody = func() { _ = part.Close() }
				break
			}
			valBytes, _ := io.ReadAll(io.LimitReader(part, 8192))
			_ = part.Close()
			val := strings.TrimSpace(string(valBytes))
			switch name {
			case "host_or_id", "host":
				if hostOrID == "" {
					hostOrID = val
				}
			case "remote_path", "path":
				if remotePath == "" {
					remotePath = val
				}
			case "overwrite":
				overwrite = strings.EqualFold(val, "true") || val == "1"
			case "backup":
				backup = strings.EqualFold(val, "true") || val == "1"
			case "create_dirs":
				createDirs = strings.EqualFold(val, "true") || val == "1"
			case "mode":
				if modeStr == "" {
					modeStr = val
				}
			}
		}
		if reader == nil {
			writeError(w, http.StatusBadRequest, "Multipart upload must include a 'file' part")
			return
		}
		defer closeBody()
	} else {
		reader = r.Body
	}

	if hostOrID == "" || remotePath == "" {
		writeError(w, http.StatusBadRequest, "host_or_id and remote_path are required")
		return
	}
	if fileName != "" && (strings.HasSuffix(remotePath, "/") || (hasWindowsDrivePrefix(remotePath) && strings.HasSuffix(remotePath, `\`))) {
		remotePath = joinRemotePath(remotePath, clientUploadFileName(fileName))
	}

	var modePtr *os.FileMode
	if modeStr != "" {
		parsed, err := strconv.ParseUint(modeStr, 8, 32)
		if err != nil || parsed > 0o7777 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid octal mode %q", modeStr))
			return
		}
		m := os.FileMode(parsed)
		modePtr = &m
	}

	sess, err := s.db.ResolveSession(hostOrID)
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	start := time.Now()
	client, err := s.mcpServer.Pool().GetClient(sess)
	if err != nil {
		s.auditAction(r, "ssh_upload_file", target, sess.ID, "upload "+remotePath+": "+err.Error(), "error", time.Since(start).Milliseconds())
		s.writeToolError(w, err)
		return
	}
	sftpSvc, err := sftp_pkg.NewService(client)
	if err != nil {
		s.auditAction(r, "ssh_upload_file", target, sess.ID, "upload "+remotePath+": "+err.Error(), "error", time.Since(start).Milliseconds())
		s.writeToolError(w, err)
		return
	}
	defer sftpSvc.Close()

	maxBytes := s.mcpServer.GuardrailsConfig().EffectiveMaxTransferBytes(0)
	upRes, err := sftpSvc.UploadStream(r.Context(), remotePath, reader, sftp_pkg.UploadOptions{
		Overwrite:  overwrite,
		Backup:     backup,
		CreateDirs: createDirs,
		Mode:       modePtr,
		MaxBytes:   maxBytes,
	})
	durationMs := time.Since(start).Milliseconds()
	if err != nil {
		s.auditAction(r, "ssh_upload_file", target, sess.ID, fmt.Sprintf("upload %s: %v", remotePath, err), "error", durationMs)
		s.writeToolError(w, err)
		return
	}

	s.auditActionWithBytes(r, "ssh_upload_file", target, sess.ID, fmt.Sprintf("http-upload -> %s (%d bytes)", upRes.RemotePath, upRes.BytesTransferred), "ok", durationMs, upRes.BytesTransferred)
	out := map[string]interface{}{
		"success":           true,
		"remote_path":       upRes.RemotePath,
		"bytes_transferred": upRes.BytesTransferred,
		"sha256":            upRes.SHA256,
		"duration_ms":       durationMs,
	}
	if upRes.BackupPath != "" {
		out["backup_path"] = upRes.BackupPath
	}
	if modeStr != "" {
		out["mode"] = modeStr
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSSHSFTPDownload streams a remote file directly to the HTTP client without buffering
// the file in memory, advertising its SHA-256 digest in the X-Transfer-SHA256 HTTP trailer.
func (s *Server) handleSSHSFTPDownload(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPRead, model.ScopeMCPRead) {
		return
	}
	q := r.URL.Query()
	hostOrID := strings.TrimSpace(q.Get("host_or_id"))
	if hostOrID == "" {
		hostOrID = strings.TrimSpace(q.Get("host"))
	}
	remotePath := strings.TrimSpace(q.Get("remote_path"))
	if remotePath == "" {
		remotePath = strings.TrimSpace(q.Get("path"))
	}
	if hostOrID == "" || remotePath == "" {
		writeError(w, http.StatusBadRequest, "host_or_id and remote_path are required")
		return
	}

	sess, err := s.db.ResolveSession(hostOrID)
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	start := time.Now()
	client, err := s.mcpServer.Pool().GetClient(sess)
	if err != nil {
		s.auditAction(r, "ssh_download_file", target, sess.ID, "download "+remotePath+": "+err.Error(), "error", time.Since(start).Milliseconds())
		s.writeToolError(w, err)
		return
	}
	sftpSvc, err := sftp_pkg.NewService(client)
	if err != nil {
		s.auditAction(r, "ssh_download_file", target, sess.ID, "download "+remotePath+": "+err.Error(), "error", time.Since(start).Milliseconds())
		s.writeToolError(w, err)
		return
	}
	defer sftpSvc.Close()

	// Pre-flight stat so missing paths, directories, permission errors, and size limits
	// return clean JSON HTTP error codes before headers are committed.
	fi, err := sftpSvc.Stat(remotePath)
	if err != nil {
		status := http.StatusInternalServerError
		lower := strings.ToLower(err.Error())
		switch {
		case os.IsNotExist(err) || strings.Contains(lower, "no such file") || strings.Contains(lower, "does not exist"):
			status = http.StatusNotFound
		case os.IsPermission(err) || strings.Contains(lower, "permission denied"):
			status = http.StatusForbidden
		}
		s.auditAction(r, "ssh_download_file", target, sess.ID, "download "+remotePath+": "+err.Error(), "error", time.Since(start).Milliseconds())
		writeError(w, status, err.Error())
		return
	}
	if fi.IsDir() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("remote path %q is a directory", remotePath))
		return
	}
	maxBytes := s.mcpServer.GuardrailsConfig().EffectiveMaxTransferBytes(0)
	if maxBytes > 0 && fi.Size() > maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("size limit exceeded: remote file is %d bytes (limit %d bytes)", fi.Size(), maxBytes))
		return
	}

	fileName := remoteBaseName(remotePath)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Trailer", "X-Transfer-SHA256")
	w.WriteHeader(http.StatusOK)

	dlRes, err := sftpSvc.DownloadStream(r.Context(), remotePath, w, sftp_pkg.DownloadOptions{
		MaxBytes: maxBytes,
	})
	durationMs := time.Since(start).Milliseconds()
	if err != nil {
		logging.Warnf("Stateless SFTP download error for %s on %s: %v", remotePath, target, err)
		s.auditAction(r, "ssh_download_file", target, sess.ID, fmt.Sprintf("http-download %s: %v", remotePath, err), "error", durationMs)
		return
	}
	w.Header().Set("X-Transfer-SHA256", dlRes.SHA256)
	s.auditActionWithBytes(r, "ssh_download_file", target, sess.ID, fmt.Sprintf("http-download %s (%d bytes, sha256=%s)", remotePath, dlRes.BytesTransferred, dlRes.SHA256[:12]), "ok", durationMs, dlRes.BytesTransferred)
}

// handleSSHSFTPTransfer streams a file directly between two managed SSH hosts via SFTP
// with zero local disk usage on Binôme.
func (s *Server) handleSSHSFTPTransfer(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSFTPWrite, model.ScopeMCPWrite) {
		return
	}
	var req map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_transfer_file", req)
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------------------- Admin Password & Known Hosts Handlers ----------------------

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeAdmin) {
		return
	}
	var req struct {
		Username    string `json:"username"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if err := s.db.SetAdminPassword(req.Username, req.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditAction(r, "auth.change_password", req.Username, "", "admin password updated", "ok", 0)
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Server) handleListKnownHosts(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSessionsRead, model.ScopeMCPRead) {
		return
	}
	hosts, err := s.db.ListKnownHosts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hosts)
}

func (s *Server) handleDeleteKnownHost(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSessionsWrite, model.ScopeMCPWrite) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Invalid known host ID")
		return
	}
	if err := s.db.DeleteKnownHost(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditAction(r, "known_hosts.delete", fmt.Sprintf("id=%d", id), "", "deleted known_host row", "ok", 0)
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": "deleted", "id": id})
}

func (s *Server) handleForgetKnownHost(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSessionsWrite, model.ScopeMCPWrite) {
		return
	}
	var req struct {
		HostOrID string `json:"host_or_id"`
		Port     int    `json:"port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := s.mcpServer.InvokeToolWithContext(r.Context(), "rest", "ssh_forget_host_key", map[string]interface{}{
		"host_or_id": req.HostOrID,
		"port":       req.Port,
	})
	if err != nil {
		s.writeToolError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------------------- JSON Helpers ----------------------

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
