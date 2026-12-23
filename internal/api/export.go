package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"binome/internal/export"
	"binome/internal/model"
)

// handleExportSSHConfig generates and streams an OpenSSH ~/.ssh/config file.
func (s *Server) handleExportSSHConfig(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsRead) {
		return
	}

	sessions, err := s.db.GetAllSessions()
	if err != nil {
		http.Error(w, "Failed to fetch sessions: "+err.Error(), http.StatusInternalServerError)
		return
	}

	folder := r.URL.Query().Get("folder")
	filtered := export.FilterSessions(sessions, folder)

	stripKeys := r.URL.Query().Get("strip_keys") != "false" // default true
	if !stripKeys && !RequireScope(w, r, model.ScopeAdmin) {
		return
	}

	content := export.SSHConfig(filtered, stripKeys)
	s.auditAction(r, "export.sshconfig", folder, "", fmt.Sprintf("sessions=%d strip_keys=%v", len(filtered), stripKeys), "ok", 0)

	filename := "config"
	if folder != "" {
		sanitized := strings.ReplaceAll(folder, "/", "_")
		filename = fmt.Sprintf("config_%s", sanitized)
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(content))
}

// handleExportMobaIni generates and streams a desktop MobaXterm (.mxtsessions / .ini) bookmark file.
func (s *Server) handleExportMobaIni(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsRead) {
		return
	}

	sessions, err := s.db.GetAllSessions()
	if err != nil {
		http.Error(w, "Failed to fetch sessions: "+err.Error(), http.StatusInternalServerError)
		return
	}

	folder := r.URL.Query().Get("folder")
	filtered := export.FilterSessions(sessions, folder)

	stripKeys := r.URL.Query().Get("strip_keys") != "false" // default true
	if !stripKeys && !RequireScope(w, r, model.ScopeAdmin) {
		return
	}

	content := export.MobaIni(filtered, stripKeys)
	s.auditAction(r, "export.mobaini", folder, "", fmt.Sprintf("sessions=%d strip_keys=%v", len(filtered), stripKeys), "ok", 0)

	timestamp := time.Now().UTC().Format("20060102_150405")
	filename := fmt.Sprintf("binome_%s.mxtsessions", timestamp)
	if folder != "" {
		sanitized := strings.ReplaceAll(folder, "/", "_")
		filename = fmt.Sprintf("binome_%s_%s.mxtsessions", sanitized, timestamp)
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(content))
}

// handleExportJSON generates and streams a structured JSON backup of sessions.
func (s *Server) handleExportJSON(w http.ResponseWriter, r *http.Request) {
	if !RequireScope(w, r, model.ScopeSessionsRead) {
		return
	}

	sessions, err := s.db.GetAllSessions()
	if err != nil {
		http.Error(w, "Failed to fetch sessions: "+err.Error(), http.StatusInternalServerError)
		return
	}

	folder := r.URL.Query().Get("folder")
	filtered := export.FilterSessions(sessions, folder)

	stripKeys := r.URL.Query().Get("strip_keys") != "false" // default true
	if !stripKeys && !RequireScope(w, r, model.ScopeAdmin) {
		return
	}

	payload, err := export.JSONBackup(filtered, stripKeys)
	if err != nil {
		http.Error(w, "Failed to generate JSON backup: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.auditAction(r, "export.json", folder, "", fmt.Sprintf("sessions=%d strip_keys=%v", len(filtered), stripKeys), "ok", 0)

	timestamp := time.Now().UTC().Format("20060102_150405")
	filename := fmt.Sprintf("binome_backup_%s.json", timestamp)

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.WriteHeader(http.StatusOK)
	w.Write(payload)
}
