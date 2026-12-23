package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"binome/internal/model"
)

type createTokenRequest struct {
	Name          string   `json:"name"`
	Permissions   []string `json:"permissions"`
	ExpiresInDays int      `json:"expires_in_days,omitempty"`
}

type tokenResponse struct {
	Token    *model.APIToken `json:"token"`
	RawToken string          `json:"raw_token,omitempty"`
}

// handleListTokens returns all stored API tokens.
func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeAdmin) {
		return
	}

	tokens, err := s.db.ListTokens()
	if err != nil {
		http.Error(w, "Failed to list tokens: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tokens)
}

// handleCreateToken generates and persists a new API access token.
func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeAdmin) {
		return
	}

	var req createTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON request body: "+err.Error(), http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "API Token"
	}

	var expiresAt *time.Time
	if req.ExpiresInDays > 0 {
		exp := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &exp
	}

	tok, rawToken, err := s.db.CreateToken(name, req.Permissions, expiresAt)
	if err != nil {
		http.Error(w, "Failed to create token: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.auditAction(r, "token.create", tok.Name, tok.ID, "scopes="+strings.Join(req.Permissions, ","), "ok", 0)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(tokenResponse{
		Token:    tok,
		RawToken: rawToken,
	})
}

// handleRotateToken invalidates an existing secret and generates a new raw token.
func (s *Server) handleRotateToken(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeAdmin) {
		return
	}

	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "Missing token ID in path", http.StatusBadRequest)
		return
	}

	tok, newRawToken, err := s.db.RotateToken(id)
	if err != nil {
		http.Error(w, "Failed to rotate token: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.auditAction(r, "token.rotate", tok.Name, tok.ID, tok.TokenPrefix, "ok", 0)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tokenResponse{
		Token:    tok,
		RawToken: newRawToken,
	})
}

// handleDeleteToken permanently deletes an API token.
func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeAdmin) {
		return
	}

	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "Missing token ID in path", http.StatusBadRequest)
		return
	}

	if err := s.db.DeleteToken(id); err != nil {
		http.Error(w, "Failed to delete token: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.auditAction(r, "token.delete", id, id, "deleted", "ok", 0)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "deleted", "id": id})
}
