package api

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"binome/internal/logging"
	"binome/internal/model"
	"binome/internal/rdp"
)

const rdpProxyTokenTTL = 60 * time.Second

type rdpProxyToken struct {
	sessionID string
	actor     string
	expiresAt time.Time
}

// rdpTokenStore holds short-lived, single-use RDCleanPath proxy_auth tokens
// bound to a specific saved RDP session ID.
type rdpTokenStore struct {
	mu     sync.Mutex
	tokens map[string]rdpProxyToken
}

func newRDPTokenStore() *rdpTokenStore {
	return &rdpTokenStore{
		tokens: make(map[string]rdpProxyToken),
	}
}

func (ts *rdpTokenStore) Issue(sessionID, actor string) (string, time.Duration, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", 0, fmt.Errorf("generate rdp proxy token: %w", err)
	}
	tok := base64.RawURLEncoding.EncodeToString(buf)
	now := time.Now()

	ts.mu.Lock()
	defer ts.mu.Unlock()
	// Opportunistically prune expired tokens.
	for k, v := range ts.tokens {
		if now.After(v.expiresAt) {
			delete(ts.tokens, k)
		}
	}
	ts.tokens[tok] = rdpProxyToken{
		sessionID: sessionID,
		actor:     actor,
		expiresAt: now.Add(rdpProxyTokenTTL),
	}
	return tok, rdpProxyTokenTTL, nil
}

// Consume atomically validates and invalidates a single-use proxy auth token
// for expectedSessionID.
func (ts *rdpTokenStore) Consume(tok, expectedSessionID string) error {
	if tok == "" {
		return &rdp.ProxyAuthError{
			Code:       rdp.ErrCodeGeneral,
			HTTPStatus: http.StatusUnauthorized,
			Message:    "missing proxy auth token",
		}
	}
	ts.mu.Lock()
	entry, ok := ts.tokens[tok]
	if ok {
		delete(ts.tokens, tok)
	}
	ts.mu.Unlock()

	if !ok {
		return &rdp.ProxyAuthError{
			Code:       rdp.ErrCodeRevoked,
			HTTPStatus: http.StatusUnauthorized,
			Message:    "invalid or already-used proxy auth token",
		}
	}
	if time.Now().After(entry.expiresAt) {
		return &rdp.ProxyAuthError{
			Code:       rdp.ErrCodeExpired,
			HTTPStatus: http.StatusUnauthorized,
			Message:    "proxy auth token expired",
		}
	}
	if entry.sessionID != expectedSessionID {
		return &rdp.ProxyAuthError{
			Code:       rdp.ErrCodeRevoked,
			HTTPStatus: http.StatusForbidden,
			Message:    "proxy auth token does not match session",
		}
	}
	return nil
}

// handleRDPToken issues a short-lived single-use RDCleanPath proxy auth token
// bound to a saved RDP session.
func (s *Server) handleRDPToken(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSSHExec, model.ScopeMCPWrite) {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "Missing session ID")
		return
	}
	sess, err := s.db.GetSession(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "Session not found")
		return
	}
	if sess.Protocol != model.ProtocolRDP {
		writeError(w, http.StatusBadRequest, "Session is not an RDP session")
		return
	}

	actor := "http"
	if p := model.PrincipalFrom(r.Context()); p != nil {
		actor = p.Actor()
	}

	tok, ttl, err := s.rdpTokens.Issue(sess.ID, actor)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to issue RDP proxy token")
		return
	}

	port := sess.Port
	if port <= 0 {
		port = 3389
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"token":        tok,
		"session_id":   sess.ID,
		"host":         sess.Host,
		"port":         port,
		"username":     sess.Username,
		"has_password": sess.Password != "",
		"password":     sess.Password,
		"expires_in":   int(ttl.Seconds()),
	})
}

// handleWSRDP serves the authenticated RDCleanPath WebSocket-to-RDP-TLS bridge
// for a saved RDP session. It strictly dials the saved session's host:port
// (never any client-supplied destination).
func (s *Server) handleWSRDP(w http.ResponseWriter, r *http.Request) {
	if !RequireAnyScope(w, r, model.ScopeSSHExec, model.ScopeMCPWrite) {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "Missing session ID", http.StatusBadRequest)
		return
	}

	sess, err := s.db.GetSession(id)
	if err != nil {
		http.Error(w, "Session not found", http.StatusNotFound)
		return
	}
	if sess.Protocol != model.ProtocolRDP {
		http.Error(w, "Session is not an RDP session", http.StatusBadRequest)
		return
	}
	if sess.Host == "" {
		http.Error(w, "RDP session has no host configured", http.StatusBadRequest)
		return
	}

	port := sess.Port
	if port <= 0 {
		port = 3389
	}
	targetAddr := net.JoinHostPort(sess.Host, strconv.Itoa(port))

	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		logging.Warnf("[RDP] WS upgrade error: %v", err)
		return
	}
	defer ws.Close()

	connectStart := time.Now()
	targetLabel := fmt.Sprintf("%s (%s)", sess.Name, targetAddr)
	s.auditAction(r, "rdp.connect", targetLabel, sess.ID, fmt.Sprintf("user=%s", sess.Username), "ok", 0)

	err = rdp.ServeRDCleanPath(r.Context(), ws, rdp.ProxyConfig{
		TargetAddr: targetAddr,
		ValidateProxyAuth: func(proxyAuth string) error {
			return s.rdpTokens.Consume(proxyAuth, sess.ID)
		},
	})

	durationMs := time.Since(connectStart).Milliseconds()
	if err != nil {
		logging.Warnf("[RDP] Session %s (%s) ended with error: %v", sess.ID, targetAddr, err)
		s.auditAction(r, "rdp.disconnect", targetLabel, sess.ID, err.Error(), "error", durationMs)
		return
	}
	s.auditAction(r, "rdp.disconnect", targetLabel, sess.ID, "closed", "ok", durationMs)
}
