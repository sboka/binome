package model

import (
	"slices"
	"time"
)

// Standard token permission scopes
const (
	ScopeAdmin         = "admin"          // Unrestricted administrative access to all endpoints
	ScopeMCPRead       = "mcp:read"       // Read sessions, bookmarks, and telemetry over MCP
	ScopeMCPWrite      = "mcp:write"      // Execute commands and file operations over MCP
	ScopeSSHExec       = "ssh:exec"       // Execute commands via REST /api/ssh/exec or WebSocket terminal
	ScopeSFTPRead      = "sftp:read"      // Browse and download files over SFTP
	ScopeSFTPWrite     = "sftp:write"     // Upload and modify files over SFTP
	ScopeSessionsRead  = "sessions:read"  // View saved sessions and folder hierarchy (credentials masked)
	ScopeSessionsWrite = "sessions:write" // Create, edit, import, organize and delete saved sessions
	ScopeAuditRead     = "audit:read"     // Read the activity audit trail
)

// AllScopes lists every valid permission scope.
var AllScopes = []string{
	ScopeAdmin, ScopeMCPRead, ScopeMCPWrite, ScopeSSHExec, ScopeSFTPRead,
	ScopeSFTPWrite, ScopeSessionsRead, ScopeSessionsWrite, ScopeAuditRead,
}

// IsValidScope reports whether s is a known permission scope.
func IsValidScope(s string) bool { return slices.Contains(AllScopes, s) }

// APIToken represents an API access token for AI agents, external integrations, and CLI tools.
type APIToken struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	TokenHash   string     `json:"-"`
	TokenPrefix string     `json:"token_prefix"`
	Permissions []string   `json:"permissions"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	Revoked     bool       `json:"revoked"`
}

// HasPermission checks if the token has the given scope or the overarching "admin" scope.
func (t *APIToken) HasPermission(scope string) bool {
	if t.Revoked {
		return false
	}
	if t.ExpiresAt != nil && time.Now().After(*t.ExpiresAt) {
		return false
	}
	if slices.Contains(t.Permissions, ScopeAdmin) {
		return true
	}
	return slices.Contains(t.Permissions, scope)
}
