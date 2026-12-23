package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"binome/internal/db"
	"binome/internal/model"
	sftp_pkg "binome/internal/sftp"
	ssh_pkg "binome/internal/ssh"
	telemetry_pkg "binome/internal/telemetry"
	"binome/internal/version"
	"github.com/google/uuid"
)

// ToolDefinition describes an MCP tool and its JSON Schema input parameters.
type ToolDefinition struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
}

// JSONRPCRequest represents an incoming JSON-RPC 2.0 message.
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// JSONRPCResponse represents an outgoing JSON-RPC 2.0 message.
type JSONRPCResponse struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      interface{}   `json:"id"`
	Result  interface{}   `json:"result,omitempty"`
	Error   *JSONRPCError `json:"error,omitempty"`
}

// JSONRPCError represents a JSON-RPC 2.0 error object.
type JSONRPCError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// ToolContent represents a content block inside an MCP tools/call result.
type ToolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// CallToolResult represents the MCP standard result for tools/call.
type CallToolResult struct {
	Content []ToolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// Server implements the Binôme Model Context Protocol (MCP) server over Stdio, SSE, and HTTP.
type Server struct {
	store      *db.Store
	pool       *ssh_pkg.ClientPool
	guardrails Guardrails
	sseClients map[string]chan []byte
	sseMu      sync.RWMutex
	tasks      map[string]*AsyncTask
	batches    map[string]*AsyncBatch
	tasksMu    sync.Mutex
	taskSeq    int64
}

// NewServer initializes a new MCP server backed by the Binôme SQLite store and SSH client pool.
func NewServer(store *db.Store, guardrails Guardrails) *Server {
	if store != nil {
		ssh_pkg.SetKnownHostStore(store)
	}
	return &Server{
		store:      store,
		pool:       ssh_pkg.NewClientPool(),
		guardrails: guardrails,
		sseClients: make(map[string]chan []byte),
		tasks:      make(map[string]*AsyncTask),
		batches:    make(map[string]*AsyncBatch),
	}
}

// Close closes all pooled SSH connections and active SSE channels.
func (s *Server) Close() {
	s.cancelAllTransferTasks()
	if s.pool != nil {
		s.pool.CloseAll()
	}
	s.sseMu.Lock()
	for id, ch := range s.sseClients {
		close(ch)
		delete(s.sseClients, id)
	}
	s.sseMu.Unlock()
}

// Pool returns the underlying SSH client pool.
func (s *Server) Pool() *ssh_pkg.ClientPool {
	return s.pool
}

// GuardrailsConfig returns the active guardrails configuration.
func (s *Server) GuardrailsConfig() Guardrails {
	return s.guardrails
}

// Tools returns the full catalog of MCP tools exposed by Binôme.
func (s *Server) Tools() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "ssh_list_hosts",
			Description: "List all saved SSH/RDP/VNC server sessions in Binôme with masked credentials. Optionally filter by folder or tag.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"folder": map[string]interface{}{
						"type":        "string",
						"description": "Optional category folder filter (case-insensitive).",
					},
					"tag": map[string]interface{}{
						"type":        "string",
						"description": "Optional tag filter (case-insensitive).",
					},
				},
			},
		},
		{
			Name:        "ssh_get_host_info",
			Description: "Retrieve detailed configuration metadata for a specific saved session by its ID, Name, or Host IP/hostname.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name (e.g. 'rpi-gateway'), user@host, or IP/hostname.",
					},
				},
				"required": []string{"host_or_id"},
			},
		},
		{
			Name:        "ssh_exec",
			Description: "Execute a non-interactive shell command on a remote SSH host managed by Binôme. Returns stdout, stderr, exit_code, and duration_ms. Long-running commands are capped by timeout_seconds (default: 30, max: 1800); use ssh_exec_async for unbounded tasks.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"command": map[string]interface{}{
						"type":        "string",
						"description": "Shell command to execute on the remote host (POSIX sh). Pass the command verbatim — standard quoting (single/double quotes, backslashes) is fully supported.",
					},
					"cwd": map[string]interface{}{
						"type":        "string",
						"description": "Optional working directory to cd into before executing the command.",
					},
					"timeout_seconds": map[string]interface{}{
						"type":        "integer",
						"description": "Command execution timeout in seconds (default: 30, max: 1800).",
					},
				},
				"required": []string{"host_or_id", "command"},
			},
		},
		{
			Name:        "ssh_read_file",
			Description: "Read the contents of a remote file via SFTP on a target host.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Absolute or relative remote file path to read.",
					},
					"max_bytes": map[string]interface{}{
						"type":        "integer",
						"description": "Maximum number of bytes to read (default: 1048576 / 1MB).",
					},
					"offset": map[string]interface{}{
						"type":        "integer",
						"description": "Skip this many leading bytes before reading (default: 0).",
					},
					"length": map[string]interface{}{
						"type":        "integer",
						"description": "Number of bytes to read from offset (overrides max_bytes when > 0; capped at 16 MiB).",
					},
				},
				"required": []string{"host_or_id", "path"},
			},
		},
		{
			Name:        "ssh_write_file",
			Description: "Write or overwrite a remote file via SFTP on a target host, optionally creating a .bak backup first.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Remote file path to write.",
					},
					"content": map[string]interface{}{
						"type":        "string",
						"description": "Text content to write into the file.",
					},
					"backup": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default), copies any existing file at path to path.bak before writing.",
					},
				},
				"required": []string{"host_or_id", "path", "content"},
			},
		},
		{
			Name:        "ssh_list_dir",
			Description: "List files and subdirectories in a remote directory via SFTP.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Remote directory path to list (default: '.' / home directory).",
					},
				},
				"required": []string{"host_or_id"},
			},
		},
		{
			Name:        "ssh_file_action",
			Description: "Perform remote SFTP file management actions: mkdir, touch, delete, rename, or chmod.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"action": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"mkdir", "touch", "delete", "rename", "chmod"},
						"description": "File action to perform.",
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Target remote path.",
					},
					"new_path": map[string]interface{}{
						"type":        "string",
						"description": "Destination path when action is 'rename'.",
					},
					"mode": map[string]interface{}{
						"type":        "string",
						"description": "Octal permissions string (e.g. '0755' or '0644') when action is 'chmod'.",
					},
				},
				"required": []string{"host_or_id", "action", "path"},
			},
		},
		{
			Name:        "ssh_get_telemetry",
			Description: "Collect real-time system telemetry (CPU %, RAM usage, Disk usage, Network Rx/Tx rate, Load Average, Uptime) from a remote SSH host.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
				},
				"required": []string{"host_or_id"},
			},
		},
		{
			Name:        "ssh_multi_exec",
			Description: "Execute a shell command simultaneously across multiple remote SSH hosts in parallel. Target hosts by an explicit list of IDs/names/IPs, by folder, or by tag. Returns aggregated per-host execution results with exit codes, stdout, stderr, and execution durations. Each host's run is capped by timeout_seconds (default: 30, max: 1800).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"hosts": map[string]interface{}{
						"type": "array",
						"items": map[string]interface{}{
							"type": "string",
						},
						"description": "Optional list of session UUIDs, session names, or host IPs to target.",
					},
					"folder": map[string]interface{}{
						"type":        "string",
						"description": "Optional category folder to target all member hosts (e.g. 'Production' or 'Homelab').",
					},
					"tag": map[string]interface{}{
						"type":        "string",
						"description": "Optional tag filter to target all hosts labeled with this tag.",
					},
					"command": map[string]interface{}{
						"type":        "string",
						"description": "Shell command to execute in parallel on all matching hosts.",
					},
					"cwd": map[string]interface{}{
						"type":        "string",
						"description": "Optional remote working directory.",
					},
					"timeout_seconds": map[string]interface{}{
						"type":        "integer",
						"description": "Timeout in seconds per host (default: 30, max: 1800).",
					},
					"max_concurrency": map[string]interface{}{
						"type":        "integer",
						"description": "Maximum number of parallel SSH sessions to run simultaneously (default: 10, max: 50).",
					},
				},
				"required": []string{"command"},
			},
		},
		{
			Name:        "ssh_list_known_hosts",
			Description: "List all SSH host public keys trusted by Binôme (trust-on-first-use records).",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "ssh_forget_host_key",
			Description: "Remove a trusted SSH host key so the next connection re-learns it (use after a legitimate host reinstall or key rotation).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Target session ID, session name, or hostname/IP whose host key should be forgotten.",
					},
					"port": map[string]interface{}{
						"type":        "integer",
						"description": "Optional SSH port (0 = all ports for that host).",
					},
				},
				"required": []string{"host_or_id"},
			},
		},
		{
			Name:        "ssh_exec_async",
			Description: "Start a detached background task on a remote SSH host via nohup. Returns immediately with task_id, remote pid, and output_path; state lives on the remote host and survives app restarts. Poll progress with ssh_get_task and kill it with ssh_cancel_task. The command is executed by POSIX sh on the remote host: pass it verbatim (single quotes, double quotes, and backslashes are handled safely — do not pre-escape or replace quote characters).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"command": map[string]interface{}{
						"type":        "string",
						"description": "Shell command to run in the background task (POSIX sh). Pass it verbatim — single quotes, double quotes, and backslashes are handled safely; do not pre-escape or strip quote characters.",
					},
					"cwd": map[string]interface{}{
						"type":        "string",
						"description": "Optional working directory to cd into before executing the command.",
					},
					"timeout_seconds": map[string]interface{}{
						"type":        "integer",
						"description": "Timeout for the launch handshake in seconds (default: 30, max: 120).",
					},
				},
				"required": []string{"host_or_id", "command"},
			},
		},
		{
			Name:        "ssh_get_task",
			Description: "Retrieve an async task's progress (ssh_exec_async, ssh_upload_file_async, or ssh_transfer_file_async): returns status (running/completed/failed/cancelled), plus exit code & output tail for exec tasks or bytes_transferred/total_bytes/sha256 for transfer tasks.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"task_id": map[string]interface{}{
						"type":        "string",
						"description": "The task_id returned by ssh_exec_async, ssh_upload_file_async, or ssh_transfer_file_async.",
					},
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname the task runs on (required for ssh_exec_async; optional for in-process transfer tasks).",
					},
					"max_bytes": map[string]interface{}{
						"type":        "integer",
						"description": "Max bytes of output tail to return for exec tasks (default: 8192, capped at 65536).",
					},
				},
				"required": []string{"task_id"},
			},
		},
		{
			Name:        "ssh_cancel_task",
			Description: "Cancel a running async task (kills the remote PID for ssh_exec_async, or aborts the stream and cleans up temp files for ssh_upload_file_async / ssh_transfer_file_async).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"task_id": map[string]interface{}{
						"type":        "string",
						"description": "The task_id returned by ssh_exec_async, ssh_upload_file_async, or ssh_transfer_file_async.",
					},
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname the task runs on (required for ssh_exec_async; optional for in-process transfer tasks).",
					},
				},
				"required": []string{"task_id"},
			},
		},
		{
			Name:        "ssh_list_tasks",
			Description: "List recent async SSH exec and file transfer tasks (newest first) with status, host, summary, progress, and exit codes. Results are kept in-process (max 200 entries).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"limit": map[string]interface{}{
						"type":        "integer",
						"description": "Maximum number of tasks to return (default: 20).",
					},
				},
			},
		},
		{
			Name:        "ssh_onboard_host",
			Description: "Register or update (idempotently) a host session in Binôme so it is immediately available in the web UI and MCP tools (e.g. ssh_list_hosts, ssh_exec). Matches existing hosts by protocol, username, host, and port; omitting secret fields on update preserves existing stored credentials.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Display name / alias for the host (e.g. 'ArmLinuxBuilder').",
					},
					"host": map[string]interface{}{
						"type":        "string",
						"description": "Hostname or IP address (e.g. '192.168.0.37').",
					},
					"port": map[string]interface{}{
						"type":        "integer",
						"description": "Port number (defaults: 22 for ssh/sftp, 3389 for rdp, 5900 for vnc).",
					},
					"protocol": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"ssh", "sftp", "rdp", "vnc"},
						"description": "Connection protocol (default: 'ssh').",
					},
					"username": map[string]interface{}{
						"type":        "string",
						"description": "Login username for the remote host.",
					},
					"auth_type": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"password", "key", "agent", "none"},
						"description": "Authentication method (inferred from credentials if omitted).",
					},
					"password": map[string]interface{}{
						"type":        "string",
						"description": "Login password (encrypted at rest; omitted on update preserves existing).",
					},
					"key_path": map[string]interface{}{
						"type":        "string",
						"description": "Path to a private key file accessible to the Binôme server.",
					},
					"key_content": map[string]interface{}{
						"type":        "string",
						"description": "Inlined PEM private key content (encrypted at rest; omitted on update preserves existing).",
					},
					"passphrase": map[string]interface{}{
						"type":        "string",
						"description": "Private key passphrase (encrypted at rest; omitted on update preserves existing).",
					},
					"folder": map[string]interface{}{
						"type":        "string",
						"description": "Category folder path (e.g. 'Homelab' or 'Work/Builders').",
					},
					"tags": map[string]interface{}{
						"type": "array",
						"items": map[string]interface{}{
							"type": "string",
						},
						"description": "Optional list of tags for filtering and multi-exec targeting.",
					},
					"proxy_jump": map[string]interface{}{
						"type":        "string",
						"description": "Optional SSH jump host / bastion alias.",
					},
					"strict_host_key_checking": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"accept-new", "yes", "no"},
						"description": "SSH host key verification policy (default: 'accept-new').",
					},
				},
				"required": []string{"name", "host"},
			},
		},
		{
			Name:        "ssh_multi_exec_async",
			Description: "Start a detached background task simultaneously across multiple remote SSH hosts (selected by hosts list, folder, or tag) via nohup. Returns immediately with a batch_id and per-host task_id/pid/output_path; partial launch failures are reported without aborting other hosts. Poll aggregate progress with ssh_get_batch or cancel all running tasks with ssh_cancel_batch.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"hosts": map[string]interface{}{
						"type": "array",
						"items": map[string]interface{}{
							"type": "string",
						},
						"description": "Optional list of session UUIDs, session names, or host IPs to target.",
					},
					"folder": map[string]interface{}{
						"type":        "string",
						"description": "Optional category folder to target all member SSH hosts (e.g. 'Production' or 'Homelab').",
					},
					"tag": map[string]interface{}{
						"type":        "string",
						"description": "Optional tag filter to target all SSH hosts labeled with this tag.",
					},
					"command": map[string]interface{}{
						"type":        "string",
						"description": "Shell command to run as a detached background task on each matched host (POSIX sh). Pass it verbatim.",
					},
					"cwd": map[string]interface{}{
						"type":        "string",
						"description": "Optional remote working directory.",
					},
					"timeout_seconds": map[string]interface{}{
						"type":        "integer",
						"description": "Timeout for the launch handshake per host in seconds (default: 30, max: 120).",
					},
					"max_concurrency": map[string]interface{}{
						"type":        "integer",
						"description": "Maximum number of parallel SSH launch handshakes (default: 10, max: 50).",
					},
				},
				"required": []string{"command"},
			},
		},
		{
			Name:        "ssh_get_batch",
			Description: "Poll aggregate progress for an ssh_multi_exec_async batch: returns overall status, counts (running/completed/failed/cancelled/launch_failed), and per-host exit codes and output tails.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"batch_id": map[string]interface{}{
						"type":        "string",
						"description": "The batch_id returned by ssh_multi_exec_async.",
					},
					"max_bytes": map[string]interface{}{
						"type":        "integer",
						"description": "Max bytes of output tail per host (default: 4096, capped at 65536).",
					},
					"max_concurrency": map[string]interface{}{
						"type":        "integer",
						"description": "Maximum number of parallel status probes (default: 10, max: 50).",
					},
				},
				"required": []string{"batch_id"},
			},
		},
		{
			Name:        "ssh_cancel_batch",
			Description: "Cancel all still-running tasks in an ssh_multi_exec_async batch by sending SIGTERM (then SIGKILL) to each remote PID.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"batch_id": map[string]interface{}{
						"type":        "string",
						"description": "The batch_id returned by ssh_multi_exec_async.",
					},
					"max_concurrency": map[string]interface{}{
						"type":        "integer",
						"description": "Maximum number of parallel cancel calls (default: 10, max: 50).",
					},
				},
				"required": []string{"batch_id"},
			},
		},
		{
			Name:        "ssh_upload_file",
			Description: "Stream a binary-safe file upload to a remote SSH host via SFTP with zero disk usage on Binôme, atomic replacement, instant O(1) .bak backup, SHA-256 verification, and parent directory creation. Provide exactly one source: source_url (HTTP/HTTPS URL streamed directly) or content_base64 (inline binary up to 16 MiB). For multi-GB URL pulls use ssh_upload_file_async; for direct workstation uploads use POST /api/ssh/sftp/upload; for host-to-host copies use ssh_transfer_file.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"source_url": map[string]interface{}{
						"type":        "string",
						"description": "HTTP or HTTPS URL fetched by Binôme and streamed directly to SFTP without touching Binôme disk or LLM context. Mutually exclusive with content_base64.",
					},
					"content_base64": map[string]interface{}{
						"type":        "string",
						"description": "Base64-encoded binary content to upload (max 16 MiB decoded). Mutually exclusive with source_url.",
					},
					"remote_path": map[string]interface{}{
						"type":        "string",
						"description": "Destination file path on the remote SSH host.",
					},
					"mode": map[string]interface{}{
						"type":        "string",
						"description": "Optional octal file permissions to apply (e.g. '0644' or '0755').",
					},
					"overwrite": map[string]interface{}{
						"type":        "boolean",
						"description": "If true, allow replacing an existing remote file (default: false).",
					},
					"backup": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default) and overwrite=true replaces an existing remote file, rename the existing file to <remote_path>.bak atomically first.",
					},
					"create_dirs": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default), automatically create missing parent directories on the remote host.",
					},
					"max_bytes": map[string]interface{}{
						"type":        "integer",
						"description": "Optional maximum transfer size in bytes (clamped to server MCP_MAX_TRANSFER_BYTES if configured).",
					},
				},
				"required": []string{"host_or_id", "remote_path"},
			},
		},
		{
			Name:        "ssh_download_file",
			Description: "Download a binary-safe remote file via SFTP returning base64-encoded bytes and SHA-256 checksum (capped at 16 MiB so LLM context stays bounded). For multi-GB workstation downloads use GET /api/ssh/sftp/download; for host-to-host copies use ssh_transfer_file or ssh_transfer_file_async.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"remote_path": map[string]interface{}{
						"type":        "string",
						"description": "Source file path on the remote SSH host.",
					},
					"max_bytes": map[string]interface{}{
						"type":        "integer",
						"description": "Optional maximum bytes to download (capped at 16 MiB and server MCP_MAX_TRANSFER_BYTES if configured).",
					},
				},
				"required": []string{"host_or_id", "remote_path"},
			},
		},
		{
			Name:        "ssh_upload_file_async",
			Description: "Start a background zero-disk streaming SFTP upload from source_url (or content_base64) without blocking the MCP stream. Returns immediately with a task_id; poll progress and SHA-256 checksum with ssh_get_task or abort with ssh_cancel_task.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"host_or_id": map[string]interface{}{
						"type":        "string",
						"description": "Session UUID, session Name, user@host, or IP/hostname.",
					},
					"source_url": map[string]interface{}{
						"type":        "string",
						"description": "HTTP or HTTPS URL fetched by Binôme and streamed directly to SFTP. Mutually exclusive with content_base64.",
					},
					"content_base64": map[string]interface{}{
						"type":        "string",
						"description": "Base64-encoded binary content to upload (max 16 MiB decoded). Mutually exclusive with source_url.",
					},
					"remote_path": map[string]interface{}{
						"type":        "string",
						"description": "Destination file path on the remote SSH host.",
					},
					"mode": map[string]interface{}{
						"type":        "string",
						"description": "Optional octal file permissions to apply (e.g. '0644' or '0755').",
					},
					"overwrite": map[string]interface{}{
						"type":        "boolean",
						"description": "If true, allow replacing an existing remote file (default: false).",
					},
					"backup": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default) and overwrite=true replaces an existing remote file, rename the existing file to <remote_path>.bak atomically first.",
					},
					"create_dirs": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default), automatically create missing parent directories on the remote host.",
					},
					"max_bytes": map[string]interface{}{
						"type":        "integer",
						"description": "Optional maximum transfer size in bytes (clamped to server MCP_MAX_TRANSFER_BYTES if configured).",
					},
				},
				"required": []string{"host_or_id", "remote_path"},
			},
		},
		{
			Name:        "ssh_transfer_file",
			Description: "Stream a file directly between two managed SSH hosts over SFTP through an in-memory pipe with zero disk usage on Binôme, concurrent packet pipelining on both ends, atomic replacement, instant O(1) .bak backup, and end-to-end SHA-256 verification. For multi-GB transfers use ssh_transfer_file_async.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"src_host": map[string]interface{}{
						"type":        "string",
						"description": "Source session UUID, session Name, user@host, or IP/hostname.",
					},
					"src_path": map[string]interface{}{
						"type":        "string",
						"description": "Source file path on src_host.",
					},
					"dst_host": map[string]interface{}{
						"type":        "string",
						"description": "Destination session UUID, session Name, user@host, or IP/hostname.",
					},
					"dst_path": map[string]interface{}{
						"type":        "string",
						"description": "Destination file path on dst_host.",
					},
					"mode": map[string]interface{}{
						"type":        "string",
						"description": "Optional octal file permissions to apply on dst_path (e.g. '0644' or '0755').",
					},
					"overwrite": map[string]interface{}{
						"type":        "boolean",
						"description": "If true, allow replacing an existing file at dst_path (default: false).",
					},
					"backup": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default) and overwrite=true replaces an existing file, rename the existing file to <dst_path>.bak atomically first.",
					},
					"create_dirs": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default), automatically create missing parent directories on dst_host.",
					},
					"max_bytes": map[string]interface{}{
						"type":        "integer",
						"description": "Optional maximum transfer size in bytes (clamped to server MCP_MAX_TRANSFER_BYTES if configured).",
					},
				},
				"required": []string{"src_host", "src_path", "dst_host", "dst_path"},
			},
		},
		{
			Name:        "ssh_transfer_file_async",
			Description: "Start a background zero-disk host-to-host SFTP stream between two managed SSH hosts without blocking the MCP stream. Returns immediately with a task_id; poll live progress and SHA-256 checksum with ssh_get_task or abort with ssh_cancel_task.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"src_host": map[string]interface{}{
						"type":        "string",
						"description": "Source session UUID, session Name, user@host, or IP/hostname.",
					},
					"src_path": map[string]interface{}{
						"type":        "string",
						"description": "Source file path on src_host.",
					},
					"dst_host": map[string]interface{}{
						"type":        "string",
						"description": "Destination session UUID, session Name, user@host, or IP/hostname.",
					},
					"dst_path": map[string]interface{}{
						"type":        "string",
						"description": "Destination file path on dst_host.",
					},
					"mode": map[string]interface{}{
						"type":        "string",
						"description": "Optional octal file permissions to apply on dst_path (e.g. '0644' or '0755').",
					},
					"overwrite": map[string]interface{}{
						"type":        "boolean",
						"description": "If true, allow replacing an existing file at dst_path (default: false).",
					},
					"backup": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default) and overwrite=true replaces an existing file, rename the existing file to <dst_path>.bak atomically first.",
					},
					"create_dirs": map[string]interface{}{
						"type":        "boolean",
						"description": "If true (default), automatically create missing parent directories on dst_host.",
					},
					"max_bytes": map[string]interface{}{
						"type":        "integer",
						"description": "Optional maximum transfer size in bytes (clamped to server MCP_MAX_TRANSFER_BYTES if configured).",
					},
				},
				"required": []string{"src_host", "src_path", "dst_host", "dst_path"},
			},
		},
	}
}

// toolRequiredScopes returns the fine-grained and MCP umbrella scopes that authorize toolName.
// A token needs ANY of the returned scopes (or ScopeAdmin).
func toolRequiredScopes(toolName string) []string {
	switch toolName {
	case "ssh_list_hosts", "ssh_get_host_info", "ssh_get_telemetry", "ssh_list_known_hosts":
		return []string{model.ScopeMCPRead, model.ScopeSessionsRead}
	case "ssh_read_file", "ssh_list_dir", "ssh_download_file":
		return []string{model.ScopeMCPRead, model.ScopeSFTPRead}
	case "ssh_write_file", "ssh_file_action", "ssh_upload_file", "ssh_upload_file_async", "ssh_transfer_file", "ssh_transfer_file_async":
		return []string{model.ScopeMCPWrite, model.ScopeSFTPWrite}
	case "ssh_exec", "ssh_multi_exec", "ssh_exec_async", "ssh_multi_exec_async", "ssh_cancel_batch":
		return []string{model.ScopeMCPWrite, model.ScopeSSHExec}
	case "ssh_cancel_task":
		return []string{model.ScopeMCPWrite, model.ScopeSSHExec, model.ScopeSFTPWrite}
	case "ssh_get_task", "ssh_list_tasks":
		return []string{model.ScopeMCPRead, model.ScopeSSHExec, model.ScopeSFTPRead, model.ScopeSFTPWrite}
	case "ssh_get_batch":
		return []string{model.ScopeMCPRead, model.ScopeSSHExec}
	case "ssh_forget_host_key", "ssh_onboard_host":
		return []string{model.ScopeMCPWrite, model.ScopeSessionsWrite}
	default:
		return []string{model.ScopeAdmin}
	}
}

// InvokeTool executes a named MCP tool with raw arguments and logs the audit record.
func (s *Server) InvokeTool(transport, toolName string, args map[string]interface{}) (interface{}, error) {
	return s.InvokeToolWithContext(context.Background(), transport, toolName, args)
}

// canonicalToolName maps server-prefixed/aliased tool names (e.g. "binome-remote_ssh_exec"
// or "server/mcp_ssh_exec") onto the closest known canonical tool name by longest known-name
// suffix match; exact names pass through unchanged; unknown names return "".
func (s *Server) canonicalToolName(name string) string {
	tools := s.Tools()
	for _, td := range tools {
		if td.Name == name {
			return name
		}
	}
	best := ""
	for _, td := range tools {
		n := td.Name
		if len(name) > len(n) && strings.HasSuffix(name, n) {
			sep := name[len(name)-len(n)-1]
			if (sep == '_' || sep == '/' || sep == '-') && len(n) > len(best) {
				best = n
			}
		}
	}
	return best
}

// InvokeToolWithContext executes a named MCP tool, enforcing token scopes when a Principal is
// present on ctx and recording actor + client IP in the audit log.
func (s *Server) InvokeToolWithContext(ctx context.Context, transport, toolName string, args map[string]interface{}) (interface{}, error) {
	start := time.Now()
	hostOrID := firstStringArg(args, "host_or_id", "host")
	p := model.PrincipalFrom(ctx)

	var (
		res       interface{}
		err       error
		sessID    string
		targetStr string = hostOrID
		summary   string
	)

	canonical := s.canonicalToolName(toolName)
	required := toolRequiredScopes(canonical)
	if !p.CanAny(required...) {
		err = fmt.Errorf("permission denied: token lacks required scope (%s) for %s", strings.Join(required, " or "), toolName)
		summary = "insufficient token scope"
	} else {
		switch canonical {
		case "ssh_list_hosts":
			folderFilter, _ := args["folder"].(string)
			tagFilter, _ := args["tag"].(string)
			summary = fmt.Sprintf("folder=%q tag=%q", folderFilter, tagFilter)
			res, err = s.toolListHosts(folderFilter, tagFilter)

		case "ssh_get_host_info":
			summary = fmt.Sprintf("info for %q", hostOrID)
			var sess *model.Session
			sess, err = s.store.ResolveSession(hostOrID)
			if err == nil {
				sessID = sess.ID
				targetStr = fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)
				res = sess.Masked()
			}

		case "ssh_exec":
			cmd := firstStringArg(args, "command", "cmd")
			cwd, _ := args["cwd"].(string)
			timeoutSec := intArg(args, "timeout_seconds", 30)
			if timeoutSec <= 0 {
				timeoutSec = 30
			}
			if timeoutSec > 1800 {
				timeoutSec = 1800
			}
			summary = truncateSummary(cmd, 160)
			res, sessID, targetStr, err = s.toolExec(hostOrID, cmd, cwd, time.Duration(timeoutSec)*time.Second)

		case "ssh_read_file":
			path := firstStringArg(args, "path", "remote_path")
			maxBytes := intArg(args, "max_bytes", 1024*1024)
			summary = fmt.Sprintf("read %s", path)
			offset := int64(intArg(args, "offset", 0))
			length := intArg(args, "length", 0)
			if length > 0 {
				maxBytes = length
				if maxBytes > 16*1024*1024 {
					maxBytes = 16 * 1024 * 1024
				}
			}
			res, sessID, targetStr, err = s.toolReadFile(hostOrID, path, maxBytes, offset)

		case "ssh_write_file":
			path := firstStringArg(args, "path", "remote_path")
			content, _ := args["content"].(string)
			backup := boolArg(args, "backup", true)
			summary = fmt.Sprintf("write %s (%d bytes, backup=%v)", path, len(content), backup)
			res, sessID, targetStr, err = s.toolWriteFile(hostOrID, path, content, backup)

		case "ssh_list_dir":
			path := firstStringArg(args, "path", "remote_path")
			if path == "" {
				path = "."
			}
			summary = fmt.Sprintf("list %s", path)
			res, sessID, targetStr, err = s.toolListDir(hostOrID, path)

		case "ssh_file_action":
			action, _ := args["action"].(string)
			path := firstStringArg(args, "path", "remote_path")
			newPath, _ := args["new_path"].(string)
			modeStr, _ := args["mode"].(string)
			summary = fmt.Sprintf("%s %s", action, path)
			res, sessID, targetStr, err = s.toolFileAction(hostOrID, action, path, newPath, modeStr)

		case "ssh_get_telemetry":
			summary = "telemetry snapshot"
			res, sessID, targetStr, err = s.toolGetTelemetry(hostOrID)

		case "ssh_multi_exec":
			timeoutSec := intArg(args, "timeout_seconds", 30)
			if timeoutSec <= 0 {
				timeoutSec = 30
			}
			if timeoutSec > 1800 {
				timeoutSec = 1800
			}
			maxConc := intArg(args, "max_concurrency", 10)
			targetStr = "multi-host"
			var multiRes *MultiExecResult
			multiRes, summary, err = s.toolMultiExec(args, time.Duration(timeoutSec)*time.Second, maxConc)
			if err == nil {
				res = multiRes
			}

		case "ssh_list_known_hosts":
			summary = "list known_hosts"
			res, err = s.store.ListKnownHosts()

		case "ssh_forget_host_key":
			port := intArg(args, "port", 0)
			res, sessID, targetStr, summary, err = s.toolForgetHostKey(hostOrID, port)

		case "ssh_exec_async":
			cmd := firstStringArg(args, "command", "cmd")
			cwd, _ := args["cwd"].(string)
			timeoutSec := intArg(args, "timeout_seconds", 30)
			if timeoutSec <= 0 {
				timeoutSec = 30
			}
			if timeoutSec > 120 {
				timeoutSec = 120
			}
			summary = fmt.Sprintf("async-launch %s", truncateSummary(cmd, 160))
			res, sessID, targetStr, err = s.taskStart(hostOrID, cmd, cwd, time.Duration(timeoutSec)*time.Second)

		case "ssh_get_task":
			taskID, _ := args["task_id"].(string)
			maxBytes := intArg(args, "max_bytes", 8192)
			summary = fmt.Sprintf("get task %s", taskID)
			res, sessID, targetStr, err = s.taskGet(hostOrID, taskID, maxBytes)

		case "ssh_cancel_task":
			taskID, _ := args["task_id"].(string)
			summary = fmt.Sprintf("cancel task %s", taskID)
			res, sessID, targetStr, err = s.taskCancel(hostOrID, taskID)

		case "ssh_list_tasks":
			limit := intArg(args, "limit", 20)
			summary = fmt.Sprintf("list async tasks limit=%d", limit)
			res, err = s.taskList(limit)

		case "ssh_onboard_host":
			res, sessID, targetStr, summary, err = s.toolOnboardHost(args)

		case "ssh_multi_exec_async":
			cmd := firstStringArg(args, "command", "cmd")
			timeoutSec := intArg(args, "timeout_seconds", 30)
			if timeoutSec <= 0 {
				timeoutSec = 30
			}
			if timeoutSec > 120 {
				timeoutSec = 120
			}
			maxConc := intArg(args, "max_concurrency", 10)
			summary = fmt.Sprintf("async-multi-launch %s", truncateSummary(cmd, 160))
			res, targetStr, err = s.taskMultiStart(args, time.Duration(timeoutSec)*time.Second, maxConc)

		case "ssh_get_batch":
			batchID, _ := args["batch_id"].(string)
			maxBytes := intArg(args, "max_bytes", 4096)
			maxConc := intArg(args, "max_concurrency", 10)
			summary = fmt.Sprintf("get batch %s", batchID)
			res, targetStr, err = s.taskBatchGet(batchID, maxBytes, maxConc)

		case "ssh_cancel_batch":
			batchID, _ := args["batch_id"].(string)
			maxConc := intArg(args, "max_concurrency", 10)
			summary = fmt.Sprintf("cancel batch %s", batchID)
			res, targetStr, err = s.taskBatchCancel(batchID, maxConc)

		case "ssh_upload_file":
			res, sessID, targetStr, summary, err = s.toolUploadFile(ctx, args)

		case "ssh_download_file":
			res, sessID, targetStr, summary, err = s.toolDownloadFile(ctx, args)

		case "ssh_upload_file_async":
			res, sessID, targetStr, summary, err = s.toolUploadFileAsync(args)

		case "ssh_transfer_file":
			res, sessID, targetStr, summary, err = s.toolTransferFile(ctx, args)

		case "ssh_transfer_file_async":
			res, sessID, targetStr, summary, err = s.toolTransferFileAsync(ctx, args)

		default:
			err = fmt.Errorf("unknown tool: %s", toolName)
		}
	}

	status := "ok"
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "guardrail blocked") || strings.Contains(msg, "permission denied") {
			status = "blocked"
		} else {
			status = "error"
		}
	}

	actor := transport
	clientIP := ""
	if p != nil {
		actor = p.Actor()
		clientIP = p.ClientIP
	}

	auditExit := int32(-1)
	auditBytes := int64(-1)
	auditErr := ""
	if err != nil {
		auditErr = truncateSummary(err.Error(), 200)
	}
	if er, ok := res.(*ssh_pkg.ExecResult); ok && er != nil {
		auditExit = int32(er.ExitCode)
		auditBytes = int64(len(er.Stdout) + len(er.Stderr))
	} else if mr, ok := res.(*MultiExecResult); ok && mr != nil {
		if mr.Failed > 0 {
			auditExit = 1
		}
	} else if m, ok := res.(map[string]interface{}); ok {
		if v, ok := m["bytes_transferred"].(int64); ok {
			auditBytes = v
		} else if v, ok := m["bytes_transferred"].(int); ok {
			auditBytes = int64(v)
		} else if v, ok := m["bytes_returned"].(int); ok {
			auditBytes = int64(v)
		} else if v, ok := m["size"].(int); ok {
			auditBytes = int64(v)
		} else if v, ok := m["bytes_written"].(int); ok {
			auditBytes = int64(v)
		}
	}

	_ = s.store.RecordAuditLog(model.MCPAuditEntry{
		Timestamp:    start.UTC(),
		Transport:    transport,
		ToolName:     toolName,
		TargetHost:   targetStr,
		SessionID:    sessID,
		Summary:      summary,
		Status:       status,
		DurationMs:   time.Since(start).Milliseconds(),
		Actor:        actor,
		ClientIP:     clientIP,
		ErrorMessage: auditErr,
		ExitCode:     auditExit,
		Bytes:        auditBytes,
	})

	return res, err
}

func (s *Server) toolOnboardHost(args map[string]interface{}) (interface{}, string, string, string, error) {
	if err := s.guardrails.ValidateWrite("ssh_onboard_host"); err != nil {
		return nil, "", "", "onboard host", err
	}

	strArg := func(key string) (string, bool) {
		raw, ok := args[key]
		if !ok || raw == nil {
			return "", false
		}
		v, ok := raw.(string)
		return v, ok
	}

	nameRaw, _ := strArg("name")
	name := strings.TrimSpace(nameRaw)
	if name == "" {
		return nil, "", "", "onboard host", fmt.Errorf("name is required")
	}

	hostRaw, _ := strArg("host")
	host := strings.TrimSpace(hostRaw)
	if host == "" {
		return nil, "", "", "onboard host", fmt.Errorf("host is required")
	}

	protoRaw, hasProto := strArg("protocol")
	proto := model.ProtocolSSH
	if hasProto && strings.TrimSpace(protoRaw) != "" {
		switch strings.ToLower(strings.TrimSpace(protoRaw)) {
		case string(model.ProtocolSSH):
			proto = model.ProtocolSSH
		case string(model.ProtocolSFTP):
			proto = model.ProtocolSFTP
		case string(model.ProtocolRDP):
			proto = model.ProtocolRDP
		case string(model.ProtocolVNC):
			proto = model.ProtocolVNC
		default:
			return nil, "", host, "onboard host", fmt.Errorf("invalid protocol %q: must be one of ssh, sftp, rdp, vnc", protoRaw)
		}
	}

	port := 0
	if rawPort, hasPort := args["port"]; hasPort && rawPort != nil {
		port = intArg(args, "port", -1)
		if port < 0 || port > 65535 {
			return nil, "", host, "onboard host", fmt.Errorf("invalid port %d: must be between 1 and 65535", port)
		}
	}
	if port == 0 {
		switch proto {
		case model.ProtocolRDP:
			port = 3389
		case model.ProtocolVNC:
			port = 5900
		default:
			port = 22
		}
	}

	usernameRaw, _ := strArg("username")
	username := strings.TrimSpace(usernameRaw)

	target := fmt.Sprintf("%s (%s:%d)", name, host, port)

	candidate := &model.Session{
		Protocol: proto,
		Host:     host,
		Port:     port,
		Username: username,
	}
	detID := candidate.DeterministicID()

	existing, err := s.store.GetSession(detID)
	if err != nil {
		existing = nil
	}

	var sess model.Session
	action := "created"
	if existing != nil {
		action = "updated"
		sess = *existing
	}

	sess.ID = detID
	sess.Name = name
	sess.Protocol = proto
	sess.Host = host
	sess.Port = port
	sess.Username = username

	if folderRaw, hasFolder := strArg("folder"); hasFolder {
		sess.Folder = strings.TrimSpace(folderRaw)
	} else if catRaw, hasCat := strArg("category"); hasCat {
		sess.Folder = strings.TrimSpace(catRaw)
	}

	if pw, hasPW := strArg("password"); hasPW && pw != "" {
		sess.Password = pw
	}
	if kp, hasKP := strArg("key_path"); hasKP {
		sess.KeyPath = strings.TrimSpace(kp)
	}
	if kc, hasKC := strArg("key_content"); hasKC && kc != "" {
		sess.KeyContent = kc
	}
	if pp, hasPP := strArg("passphrase"); hasPP && pp != "" {
		sess.Passphrase = pp
	}
	if pj, hasPJ := strArg("proxy_jump"); hasPJ {
		sess.ProxyJump = strings.TrimSpace(pj)
	}
	if shkc, hasSHKC := strArg("strict_host_key_checking"); hasSHKC && strings.TrimSpace(shkc) != "" {
		sess.StrictHostKeyChecking = model.NormalizeHostKeyPolicy(shkc)
	}

	if rawTags, hasTags := args["tags"]; hasTags && rawTags != nil {
		var parsedTags []string
		switch tv := rawTags.(type) {
		case []interface{}:
			for _, item := range tv {
				if sItem, ok := item.(string); ok {
					if trimmed := strings.TrimSpace(sItem); trimmed != "" {
						parsedTags = append(parsedTags, trimmed)
					}
				}
			}
		case []string:
			for _, sItem := range tv {
				if trimmed := strings.TrimSpace(sItem); trimmed != "" {
					parsedTags = append(parsedTags, trimmed)
				}
			}
		}
		sess.Tags = parsedTags
	}

	authRaw, hasAuth := strArg("auth_type")
	if hasAuth && strings.TrimSpace(authRaw) != "" {
		switch strings.ToLower(strings.TrimSpace(authRaw)) {
		case string(model.AuthTypePassword):
			sess.AuthType = model.AuthTypePassword
		case string(model.AuthTypeKey):
			sess.AuthType = model.AuthTypeKey
		case string(model.AuthTypeAgent):
			sess.AuthType = model.AuthTypeAgent
		case string(model.AuthTypeNone):
			sess.AuthType = model.AuthTypeNone
		default:
			return nil, detID, target, "onboard host", fmt.Errorf("invalid auth_type %q: must be one of password, key, agent, none", authRaw)
		}
	} else if existing == nil || sess.AuthType == "" {
		if sess.KeyContent != "" || sess.KeyPath != "" {
			sess.AuthType = model.AuthTypeKey
		} else {
			sess.AuthType = model.AuthTypePassword
		}
	}

	if err := s.store.SaveSession(&sess); err != nil {
		return nil, detID, target, "onboard host", fmt.Errorf("failed to save session: %w", err)
	}

	if action == "updated" && s.pool != nil {
		s.pool.EvictHost(sess.Host, sess.Port)
	}

	saved, err := s.store.GetSession(detID)
	if err != nil || saved == nil {
		saved = &sess
	}

	summary := fmt.Sprintf("%s %s (%s://%s:%d folder=%q auth=%s)", action, saved.Name, saved.Protocol, saved.Host, saved.Port, saved.Folder, saved.AuthType)
	return map[string]interface{}{
		"action":  action,
		"session": saved.Masked(),
	}, saved.ID, target, summary, nil
}

func (s *Server) toolForgetHostKey(hostOrID string, port int) (interface{}, string, string, string, error) {
	if err := s.guardrails.ValidateWrite("ssh_forget_host_key"); err != nil {
		return nil, "", hostOrID, "forget host key", err
	}
	host := strings.TrimSpace(hostOrID)
	if host == "" {
		return nil, "", "", "", fmt.Errorf("host_or_id is required")
	}
	sessID := ""
	if sess, err := s.store.ResolveSession(host); err == nil && sess != nil {
		sessID = sess.ID
		host = sess.Host
		if port == 0 {
			port = sess.Port
		}
	}
	n, err := s.store.DeleteKnownHostsByEndpoint(host, port)
	if err != nil {
		return nil, sessID, host, "forget host key", err
	}
	s.pool.EvictHost(host, port)
	summary := fmt.Sprintf("forgot %d key(s) for %s:%d", n, host, port)
	return map[string]interface{}{
		"host":    host,
		"port":    port,
		"deleted": n,
	}, sessID, fmt.Sprintf("%s:%d", host, port), summary, nil
}

func (s *Server) toolListHosts(folderFilter, tagFilter string) ([]model.Session, error) {
	sessions, err := s.store.GetAllSessions()
	if err != nil {
		return nil, err
	}
	folderFilter = strings.ToLower(strings.TrimSpace(folderFilter))
	tagFilter = strings.ToLower(strings.TrimSpace(tagFilter))

	result := make([]model.Session, 0, len(sessions))
	for _, sess := range sessions {
		if folderFilter != "" && strings.ToLower(sess.Folder) != folderFilter {
			continue
		}
		if tagFilter != "" {
			matchedTag := false
			for _, t := range sess.Tags {
				if strings.ToLower(t) == tagFilter {
					matchedTag = true
					break
				}
			}
			if !matchedTag {
				continue
			}
		}
		result = append(result, sess.Masked())
	}
	return result, nil
}

func (s *Server) toolExec(hostOrID, command, cwd string, timeout time.Duration) (interface{}, string, string, error) {
	if err := s.guardrails.ValidateCommand(command); err != nil {
		return nil, "", hostOrID, err
	}
	sess, err := s.store.ResolveSession(hostOrID)
	if err != nil {
		return nil, "", hostOrID, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, err
	}
	execRes, err := ssh_pkg.ExecCommand(client, command, cwd, timeout)
	if err != nil && execRes == nil {
		return nil, sess.ID, target, err
	}
	return execRes, sess.ID, target, err
}

func (s *Server) toolReadFile(hostOrID, filePath string, maxBytes int, offset int64) (interface{}, string, string, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, "", hostOrID, fmt.Errorf("path is required")
	}
	if maxBytes <= 0 {
		maxBytes = 1024 * 1024
	}
	sess, err := s.store.ResolveSession(hostOrID)
	if err != nil {
		return nil, "", hostOrID, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, err
	}
	sftpSvc, err := sftp_pkg.NewService(client)
	if err != nil {
		return nil, sess.ID, target, err
	}
	defer sftpSvc.Close()

	data, totalSize, truncated, err := sftpSvc.ReadFileRange(filePath, offset, int64(maxBytes))
	if err != nil {
		return nil, sess.ID, target, err
	}
	return map[string]interface{}{
		"path":           filePath,
		"size":           totalSize,
		"offset":         offset,
		"bytes_returned": len(data),
		"is_truncated":   truncated,
		"content":        string(data),
	}, sess.ID, target, nil
}

func (s *Server) toolWriteFile(hostOrID, filePath, content string, backup bool) (interface{}, string, string, error) {
	if err := s.guardrails.ValidateWrite("ssh_write_file"); err != nil {
		return nil, "", hostOrID, err
	}
	if strings.TrimSpace(filePath) == "" {
		return nil, "", hostOrID, fmt.Errorf("path is required")
	}
	sess, err := s.store.ResolveSession(hostOrID)
	if err != nil {
		return nil, "", hostOrID, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, err
	}
	sftpSvc, err := sftp_pkg.NewService(client)
	if err != nil {
		return nil, sess.ID, target, err
	}
	defer sftpSvc.Close()

	backupPath := ""
	if backup {
		if existing, rErr := sftpSvc.ReadFile(filePath); rErr == nil {
			backupPath = filePath + ".bak"
			_ = sftpSvc.WriteFile(backupPath, existing)
		}
	}

	data := []byte(content)
	if err := sftpSvc.WriteFile(filePath, data); err != nil {
		return nil, sess.ID, target, err
	}
	return map[string]interface{}{
		"success":       true,
		"path":          filePath,
		"bytes_written": len(data),
		"backup_path":   backupPath,
	}, sess.ID, target, nil
}

func (s *Server) toolListDir(hostOrID, dirPath string) (interface{}, string, string, error) {
	sess, err := s.store.ResolveSession(hostOrID)
	if err != nil {
		return nil, "", hostOrID, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, err
	}
	sftpSvc, err := sftp_pkg.NewService(client)
	if err != nil {
		return nil, sess.ID, target, err
	}
	defer sftpSvc.Close()

	entries, err := sftpSvc.List(dirPath)
	if err != nil {
		return nil, sess.ID, target, err
	}
	return entries, sess.ID, target, nil
}

func (s *Server) toolFileAction(hostOrID, action, path, newPath, modeStr string) (interface{}, string, string, error) {
	if err := s.guardrails.ValidateWrite("ssh_file_action:" + action); err != nil {
		return nil, "", hostOrID, err
	}
	if strings.TrimSpace(path) == "" {
		return nil, "", hostOrID, fmt.Errorf("path is required")
	}
	sess, err := s.store.ResolveSession(hostOrID)
	if err != nil {
		return nil, "", hostOrID, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, err
	}
	sftpSvc, err := sftp_pkg.NewService(client)
	if err != nil {
		return nil, sess.ID, target, err
	}
	defer sftpSvc.Close()

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "mkdir":
		err = sftpSvc.Mkdir(path)
	case "touch":
		err = sftpSvc.WriteFile(path, []byte{})
	case "delete", "remove", "rm":
		err = sftpSvc.Remove(path)
	case "rename", "mv":
		if strings.TrimSpace(newPath) == "" {
			return nil, sess.ID, target, fmt.Errorf("new_path is required for rename")
		}
		err = sftpSvc.Rename(path, newPath)
	case "chmod":
		parsed, pErr := strconv.ParseUint(modeStr, 8, 32)
		if pErr != nil {
			return nil, sess.ID, target, fmt.Errorf("invalid octal mode %q: %w", modeStr, pErr)
		}
		err = sftpSvc.Chmod(path, os.FileMode(parsed))
	default:
		return nil, sess.ID, target, fmt.Errorf("unsupported action: %s", action)
	}
	if err != nil {
		return nil, sess.ID, target, err
	}
	return map[string]interface{}{
		"status": "ok",
		"action": action,
		"path":   path,
	}, sess.ID, target, nil
}

func (s *Server) toolGetTelemetry(hostOrID string) (interface{}, string, string, error) {
	sess, err := s.store.ResolveSession(hostOrID)
	if err != nil {
		return nil, "", hostOrID, err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)

	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, err
	}
	snapshot, err := telemetry_pkg.CollectSnapshot(client)
	if err != nil {
		return nil, sess.ID, target, err
	}
	return snapshot, sess.ID, target, nil
}

// MultiExecHostResult captures the execution result on a single remote host.
type MultiExecHostResult struct {
	Host       string `json:"host"`
	SessionID  string `json:"session_id"`
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// MultiExecResult encapsulates the aggregate execution across all targeted hosts.
type MultiExecResult struct {
	Command    string                `json:"command"`
	TotalHosts int                   `json:"total_hosts"`
	Successful int                   `json:"successful"`
	Failed     int                   `json:"failed"`
	DurationMS int64                 `json:"duration_ms"`
	Results    []MultiExecHostResult `json:"results"`
}

func (s *Server) resolveMultiExecTargets(args map[string]interface{}) (map[string]*model.Session, error) {
	targetsMap := make(map[string]*model.Session)

	// 1. Explicit hosts list
	if rawHosts, ok := args["hosts"]; ok && rawHosts != nil {
		var hostList []string
		if slice, ok := rawHosts.([]interface{}); ok {
			for _, item := range slice {
				if str, ok := item.(string); ok && strings.TrimSpace(str) != "" {
					hostList = append(hostList, strings.TrimSpace(str))
				}
			}
		} else if slice, ok := rawHosts.([]string); ok {
			hostList = slice
		}

		for _, h := range hostList {
			sess, err := s.store.ResolveSession(h)
			if err == nil && sess != nil {
				targetsMap[sess.ID] = sess
			}
		}
	}

	// 2. Folder filter
	folderFilter, _ := args["folder"].(string)
	folderFilter = strings.TrimSpace(folderFilter)

	// 3. Tag filter
	tagFilter, _ := args["tag"].(string)
	tagFilter = strings.TrimSpace(tagFilter)

	if folderFilter != "" || tagFilter != "" {
		allSessions, err := s.store.GetAllSessions()
		if err == nil {
			for _, sess := range allSessions {
				if sess.Protocol != "" && sess.Protocol != model.ProtocolSSH {
					continue
				}
				matchFolder := folderFilter == "" || strings.EqualFold(sess.Folder, folderFilter) ||
					strings.HasPrefix(strings.ToLower(sess.Folder), strings.ToLower(folderFilter)+"/")

				matchTag := true
				if tagFilter != "" {
					matchTag = false
					for _, t := range sess.Tags {
						if strings.EqualFold(t, tagFilter) {
							matchTag = true
							break
						}
					}
				}

				if matchFolder && matchTag {
					sCopy := sess
					targetsMap[sess.ID] = &sCopy
				}
			}
		}
	}

	if len(targetsMap) == 0 {
		return nil, fmt.Errorf("no matching SSH hosts found for specified criteria (hosts, folder=%q, tag=%q)", folderFilter, tagFilter)
	}
	return targetsMap, nil
}

func (s *Server) toolMultiExec(args map[string]interface{}, timeout time.Duration, maxConcurrency int) (*MultiExecResult, string, error) {
	cmd := strings.TrimSpace(firstStringArg(args, "command", "cmd"))
	if cmd == "" {
		return nil, "", fmt.Errorf("command is required")
	}

	if err := s.guardrails.ValidateCommand(cmd); err != nil {
		return nil, "", err
	}

	cwd, _ := args["cwd"].(string)

	targetsMap, err := s.resolveMultiExecTargets(args)
	if err != nil {
		return nil, "", err
	}

	if maxConcurrency <= 0 {
		maxConcurrency = 10
	}
	if maxConcurrency > 50 {
		maxConcurrency = 50
	}

	start := time.Now()
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	var results []MultiExecHostResult
	var targetNames []string

	for _, sess := range targetsMap {
		targetNames = append(targetNames, sess.Name)
		wg.Add(1)
		go func(target *model.Session) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			hostStart := time.Now()
			client, err := s.pool.GetClient(target)
			if err != nil {
				mu.Lock()
				results = append(results, MultiExecHostResult{
					Host:       target.Name,
					SessionID:  target.ID,
					ExitCode:   -1,
					DurationMS: time.Since(hostStart).Milliseconds(),
					Error:      fmt.Sprintf("connection error: %v", err),
				})
				mu.Unlock()
				return
			}

			execRes, err := ssh_pkg.ExecCommand(client, cmd, cwd, timeout)
			hostDuration := time.Since(hostStart).Milliseconds()

			resItem := MultiExecHostResult{
				Host:       target.Name,
				SessionID:  target.ID,
				DurationMS: hostDuration,
			}
			if execRes != nil {
				resItem.ExitCode = execRes.ExitCode
				resItem.Stdout = execRes.Stdout
				resItem.Stderr = execRes.Stderr
			}
			if err != nil {
				resItem.Error = err.Error()
				if execRes == nil {
					resItem.ExitCode = -1
				}
			}

			mu.Lock()
			results = append(results, resItem)
			mu.Unlock()
		}(sess)
	}

	wg.Wait()

	successful := 0
	failed := 0
	for _, r := range results {
		if r.ExitCode == 0 && r.Error == "" {
			successful++
		} else {
			failed++
		}
	}

	totalDuration := time.Since(start).Milliseconds()
	summary := fmt.Sprintf("multi_exec (%d hosts: %s): %s", len(results), strings.Join(targetNames, ","), truncateSummary(cmd, 60))

	return &MultiExecResult{
		Command:    cmd,
		TotalHosts: len(results),
		Successful: successful,
		Failed:     failed,
		DurationMS: totalDuration,
		Results:    results,
	}, summary, nil
}

// HandleJSONRPC processes a single JSON-RPC 2.0 request and returns a response (or nil for notifications).
func (s *Server) HandleJSONRPC(transport string, rawReq []byte) *JSONRPCResponse {
	return s.HandleJSONRPCWithContext(context.Background(), transport, rawReq)
}

// HandleJSONRPCWithContext processes a JSON-RPC 2.0 request using ctx for authorization and audit attribution.
func (s *Server) HandleJSONRPCWithContext(ctx context.Context, transport string, rawReq []byte) *JSONRPCResponse {
	var req JSONRPCRequest
	if err := json.Unmarshal(rawReq, &req); err != nil {
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      nil,
			Error: &JSONRPCError{
				Code:    -32700,
				Message: "Parse error: " + err.Error(),
			},
		}
	}

	// Notifications do not have an ID and do not expect a response
	if req.ID == nil && (strings.HasPrefix(req.Method, "notifications/") || req.Method == "initialized") {
		return nil
	}

	switch req.Method {
	case "initialize":
		protocolVersion := "2024-11-05"
		var initParams struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &initParams) == nil {
			if initParams.ProtocolVersion == "2025-03-26" {
				protocolVersion = "2025-03-26"
			}
		}
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"protocolVersion": protocolVersion,
				"capabilities": map[string]interface{}{
					"tools":                map[string]interface{}{"listChanged": false},
					"resources":            map[string]interface{}{"subscribe": false, "listChanged": false},
					"prompts":              map[string]interface{}{"listChanged": false},
					"longRunningOperation": map[string]interface{}{"maxTimeoutSeconds": 1800, "ssePingKeepaliveSeconds": 25},
				},
				"serverInfo": map[string]interface{}{
					"name":    "binome-mcp",
					"version": version.Version,
					"notes":   "ssh_exec / ssh_multi_exec accept timeout_seconds up to 1800 (long-running ops: background the command and poll).",
				},
			},
		}

	case "ping":
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{},
		}

	case "tools/list":
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"tools": s.Tools(),
			},
		}

	case "tools/call":
		var callParams struct {
			Name      string                 `json:"name"`
			Arguments map[string]interface{} `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &callParams); err != nil {
			return &JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error: &JSONRPCError{
					Code:    -32602,
					Message: "Invalid tool call params: " + err.Error(),
				},
			}
		}
		if callParams.Arguments == nil {
			callParams.Arguments = make(map[string]interface{})
		}
		res, err := s.InvokeToolWithContext(ctx, transport, callParams.Name, callParams.Arguments)
		if err != nil {
			errText := err.Error()
			if res != nil {
				if pretty := marshalPrettyNoEscape(res); pretty != "" {
					errText = fmt.Sprintf("%s\n%s", errText, pretty)
				}
			}
			return &JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: CallToolResult{
					Content: []ToolContent{{Type: "text", Text: errText}},
					IsError: true,
				},
			}
		}
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: CallToolResult{
				Content: []ToolContent{{Type: "text", Text: marshalPrettyNoEscape(res)}},
				IsError: false,
			},
		}

	case "resources/list":
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"resources": []map[string]interface{}{
					{
						"uri":         "sessions://catalog",
						"name":        "Binôme Saved Sessions Catalog",
						"description": "JSON list of all saved server sessions managed by Binôme (credentials masked).",
						"mimeType":    "application/json",
					},
				},
			},
		}

	case "resources/read":
		if p := model.PrincipalFrom(ctx); !p.CanAny(model.ScopeMCPRead, model.ScopeSessionsRead) {
			return &JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error: &JSONRPCError{
					Code:    -32600,
					Message: "Permission denied: token lacks mcp:read or sessions:read scope",
				},
			}
		}
		var readParams struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &readParams)
		if readParams.URI != "sessions://catalog" {
			return &JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error: &JSONRPCError{
					Code:    -32602,
					Message: fmt.Sprintf("Unknown resource URI: %s", readParams.URI),
				},
			}
		}
		hosts, err := s.toolListHosts("", "")
		if err != nil {
			return &JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error: &JSONRPCError{
					Code:    -32603,
					Message: err.Error(),
				},
			}
		}
		data, _ := json.MarshalIndent(hosts, "", "  ")
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"contents": []map[string]interface{}{
					{
						"uri":      "sessions://catalog",
						"mimeType": "application/json",
						"text":     string(data),
					},
				},
			},
		}

	case "prompts/list":
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"prompts": []map[string]interface{}{
					{
						"name":        "diagnose_host",
						"description": "Perform a comprehensive health, resource, and service triage on a target SSH host.",
						"arguments": []map[string]interface{}{
							{
								"name":        "host_or_id",
								"description": "Target session name, ID, or IP address.",
								"required":    true,
							},
						},
					},
				},
			},
		}

	case "prompts/get":
		var promptParams struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &promptParams)
		hostTarget := promptParams.Arguments["host_or_id"]
		if hostTarget == "" {
			hostTarget = "<host_or_id>"
		}
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"description": fmt.Sprintf("Health and service diagnostic workflow for %s", hostTarget),
				"messages": []map[string]interface{}{
					{
						"role": "user",
						"content": map[string]interface{}{
							"type": "text",
							"text": fmt.Sprintf("Please diagnose the remote host %q using Binôme MCP tools:\n1. Call ssh_get_telemetry to check CPU, RAM, Disk, and Load Average.\n2. Call ssh_exec to inspect failed systemd units (`systemctl --failed --no-pager`) and recent kernel/system errors (`journalctl -p err -n 30 --no-pager`).\n3. Summarize findings and recommend any corrective actions.", hostTarget),
						},
					},
				},
			},
		}

	default:
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error: &JSONRPCError{
				Code:    -32601,
				Message: fmt.Sprintf("Method not found: %s", req.Method),
			},
		}
	}
}

// ServeStdio runs the MCP JSON-RPC 2.0 loop over standard input/output streams.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	// Support up to 10MB JSON-RPC payloads
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 10*1024*1024)

	var writeMu sync.Mutex
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		resp := s.HandleJSONRPC("stdio", []byte(line))
		if resp == nil {
			continue
		}

		encoded, err := json.Marshal(resp)
		if err != nil {
			continue
		}

		writeMu.Lock()
		_, _ = out.Write(append(encoded, '\n'))
		writeMu.Unlock()
	}
	return scanner.Err()
}

// HandleSSE serves the MCP HTTP+SSE endpoint (GET /mcp/sse).
func (s *Server) HandleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	sessionID := uuid.New().String()
	ch := make(chan []byte, 32)

	s.sseMu.Lock()
	s.sseClients[sessionID] = ch
	s.sseMu.Unlock()

	defer func() {
		s.sseMu.Lock()
		if existing, exists := s.sseClients[sessionID]; exists {
			delete(s.sseClients, sessionID)
			close(existing)
		}
		s.sseMu.Unlock()
	}()

	// Send the initial endpoint event per MCP HTTP+SSE specification.
	// If the SSE stream was authenticated via ?token=..., propagate the token onto the
	// message endpoint URL so MCP clients that only put the token on the SSE URL still
	// authenticate their POST /mcp/message calls.
	endpointURL := fmt.Sprintf("/mcp/message?sessionId=%s", sessionID)
	if tok := r.URL.Query().Get("token"); tok != "" {
		endpointURL += "&token=" + tok
	}
	_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", endpointURL)
	flusher.Flush()

	keepAliveTicker := time.NewTicker(25 * time.Second)
	defer keepAliveTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepAliveTicker.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case msg, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(msg))
			flusher.Flush()
		}
	}
}

// HandleMessage handles JSON-RPC 2.0 requests via POST /mcp/message (SSE session) or POST /mcp (Streamable HTTP).
func (s *Server) HandleMessage(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024))
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusBadRequest)
		return
	}

	sessionID := r.URL.Query().Get("sessionId")
	transport := "http"
	if sessionID != "" {
		transport = "sse"
	}

	resp := s.HandleJSONRPCWithContext(r.Context(), transport, body)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	encoded, err := json.Marshal(resp)
	if err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
		return
	}

	// If associated with an active SSE stream, push to the SSE channel as well
	if sessionID != "" {
		s.sseMu.RLock()
		ch, exists := s.sseClients[sessionID]
		s.sseMu.RUnlock()
		if exists {
			select {
			case ch <- encoded:
			default:
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(encoded)
}

func firstStringArg(args map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if raw, ok := args[k]; ok && raw != nil {
			if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

func intArg(args map[string]interface{}, key string, def int) int {
	val, ok := args[key]
	if !ok || val == nil {
		return def
	}
	switch v := val.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		if parsed, err := strconv.Atoi(v); err == nil {
			return parsed
		}
	}
	return def
}

func boolArg(args map[string]interface{}, key string, def bool) bool {
	val, ok := args[key]
	if !ok || val == nil {
		return def
	}
	switch v := val.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true") || v == "1"
	}
	return def
}

func truncateSummary(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func marshalPrettyNoEscape(v interface{}) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return ""
	}
	return strings.TrimRight(buf.String(), "\r\n")
}
