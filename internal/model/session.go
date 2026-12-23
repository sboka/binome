package model

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Protocol represents the supported connection protocol.
type Protocol string

const (
	ProtocolSSH  Protocol = "ssh"
	ProtocolSFTP Protocol = "sftp"
	ProtocolRDP  Protocol = "rdp"
	ProtocolVNC  Protocol = "vnc"
)

// AuthType represents how the session authenticates.
type AuthType string

const (
	AuthTypePassword AuthType = "password"
	AuthTypeKey      AuthType = "key"
	AuthTypeAgent    AuthType = "agent"
	AuthTypeNone     AuthType = "none"
)

// Session represents a saved server connection.
type Session struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Folder         string   `json:"folder"` // Folder path, e.g. "Work/Cloud" or "" for root
	Protocol       Protocol `json:"protocol"`
	Host           string   `json:"host"`
	Port           int      `json:"port"`
	Username       string   `json:"username"`
	AuthType       AuthType `json:"auth_type"`
	Password       string   `json:"password,omitempty"`        // Encrypted at rest (AES-256-GCM)
	KeyPath        string   `json:"key_path,omitempty"`        // Path to private key file
	KeyContent     string   `json:"key_content,omitempty"`     // Inlined private key PEM if uploaded (encrypted at rest)
	Passphrase     string   `json:"passphrase,omitempty"`      // Private key passphrase (encrypted at rest)
	ProxyJump      string   `json:"proxy_jump,omitempty"`      // Jump host / bastion alias
	InitialCommand string   `json:"initial_command,omitempty"` // Command to run on connect
	TerminalFont   string   `json:"terminal_font,omitempty"`
	TerminalTheme  string   `json:"terminal_theme,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	// StrictHostKeyChecking mirrors the OpenSSH option: "accept-new" (default, trust on first use),
	// "yes" (only connect to already-known hosts) or "no" (never block, log mismatches).
	StrictHostKeyChecking string    `json:"strict_host_key_checking,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// Placeholders returned in place of stored secrets by API/MCP responses.
const (
	MaskedSecret = "********"
	MaskedKey    = "[REDACTED_PRIVATE_KEY]"
)

// IsMaskedPlaceholder reports whether v is one of the masking placeholders (i.e. "unchanged").
func IsMaskedPlaceholder(v string) bool {
	return v == MaskedSecret || v == MaskedKey
}

// Host key checking policies (OpenSSH StrictHostKeyChecking semantics).
const (
	HostKeyPolicyAcceptNew = "accept-new"
	HostKeyPolicyYes       = "yes"
	HostKeyPolicyNo        = "no"
)

// NormalizeHostKeyPolicy maps OpenSSH spellings onto the supported policies.
// "ask" (OpenSSH's interactive default) behaves like accept-new since there is no TTY prompt.
func NormalizeHostKeyPolicy(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "yes", "true", "strict":
		return HostKeyPolicyYes
	case "no", "off", "false":
		return HostKeyPolicyNo
	default:
		return HostKeyPolicyAcceptNew
	}
}

// KnownHost is a trusted SSH host public key (trust-on-first-use record or imported).
type KnownHost struct {
	ID          int64     `json:"id"`
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	KeyType     string    `json:"key_type"`
	PublicKey   string    `json:"public_key"` // base64 SSH wire format
	Fingerprint string    `json:"fingerprint"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
}

// DeterministicID produces a stable UUIDv5 based on protocol, username, host, and port.
func (s *Session) DeterministicID() string {
	proto := string(s.Protocol)
	if proto == "" {
		proto = "ssh"
	}
	port := s.Port
	if port <= 0 {
		if proto == "rdp" {
			port = 3389
		} else if proto == "vnc" {
			port = 5900
		} else {
			port = 22
		}
	}
	// Normalize username and host (case-insensitive for host)
	canonical := strings.ToLower(strings.TrimSpace(proto)) + "://" +
		strings.TrimSpace(s.Username) + "@" +
		strings.ToLower(strings.TrimSpace(s.Host)) + ":" +
		fmt.Sprintf("%d", port)
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(canonical)).String()
}

// HostTelemetry represents real-time remote host metrics.
type HostTelemetry struct {
	CPUPercent     float64 `json:"cpu_percent"`
	RAMUsedBytes   uint64  `json:"ram_used_bytes"`
	RAMTotalBytes  uint64  `json:"ram_total_bytes"`
	RAMPercent     float64 `json:"ram_percent"`
	DiskUsedBytes  uint64  `json:"disk_used_bytes"`
	DiskTotalBytes uint64  `json:"disk_total_bytes"`
	DiskPercent    float64 `json:"disk_percent"`
	NetRxBytesSec  uint64  `json:"net_rx_bytes_sec"`
	NetTxBytesSec  uint64  `json:"net_tx_bytes_sec"`
	UptimeSeconds  uint64  `json:"uptime_seconds"`
	LoadAvg1       float64 `json:"load_avg_1"`
	LoadAvg5       float64 `json:"load_avg_5"`
	LoadAvg15      float64 `json:"load_avg_15"`
	CWD            string  `json:"cwd,omitempty"`
}

// Masked returns a copy of Session with sensitive credentials masked for safe API/MCP exposure.
func (s Session) Masked() Session {
	if s.Password != "" {
		s.Password = MaskedSecret
	}
	if s.KeyContent != "" {
		s.KeyContent = MaskedKey
	}
	if s.Passphrase != "" {
		s.Passphrase = MaskedSecret
	}
	return s
}

// MaskAll returns masked copies of the given sessions.
func MaskAll(in []Session) []Session {
	out := make([]Session, len(in))
	for i := range in {
		out[i] = in[i].Masked()
	}
	return out
}

// MCPAuditEntry represents an audit log record of an MCP or API tool invocation.
type MCPAuditEntry struct {
	ID           int64     `json:"id"`
	Timestamp    time.Time `json:"timestamp"`
	Transport    string    `json:"transport"`
	ToolName     string    `json:"tool_name"`
	TargetHost   string    `json:"target_host"`
	SessionID    string    `json:"session_id"`
	Summary      string    `json:"summary"`
	Status       string    `json:"status"`
	DurationMs   int64     `json:"duration_ms"`
	Actor        string    `json:"actor"`         // Who performed the action (admin user, token name, stdio, ...)
	ClientIP     string    `json:"client_ip"`     // Remote address of the caller (empty for stdio)
	ErrorMessage string    `json:"error_message"` // Truncated error text when status != ok
	ExitCode     int32     `json:"exit_code"`     // Command exit code (exec tools); -1 = not applicable/unknown
	Bytes        int64     `json:"bytes"`         // Bytes moved/observed (stdout+stderr for exec, file size for read, bytes written for write); -1 = not applicable/unknown
}
