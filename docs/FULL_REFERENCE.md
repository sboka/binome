# Binôme: Native Web Remote Management & Terminal Suite

An embedded, web-native server management application inspired by the MobaXterm workflow—tabbed terminals, real-time "SFTP follows terminal path" tracking, live host telemetry, integrated code editing and visual diffing, in-tab RDP, and configuration import—plus a native Model Context Protocol (MCP) server for AI agents and mobile responsiveness. It ships without Wine, without an X11 virtual display, and without external sidecars: the Go binary embeds the Vue 3 SPA and uses pure-Go SQLite, so no separate frontend server or native database driver is required at runtime.

Packaged as a single standalone Go binary or a multi-stage Alpine container, and accessed from modern web browsers and AI agent clients.

---

## Key Features

- **Hardware-Accelerated Tabbed Terminals**: High-performance `xterm.js` terminal tabs with persistent DOM mounting, split views (single, vertical, horizontal, quad grid), and multi-execution command broadcasting.
- **Native SSH Model Context Protocol (MCP) Server**: Full JSON-RPC 2.0 implementation supporting Stdio, Server-Sent Events, and Streamable HTTP. Twenty-four registered tools cover host discovery/onboarding and trusted host-key management, synchronous/fleet/async command execution with task polling/cancellation, file browsing and streaming transfers, and host telemetry:
  - Hosts: `ssh_list_hosts`, `ssh_get_host_info`, `ssh_onboard_host`, `ssh_list_known_hosts`, `ssh_forget_host_key`
  - Commands/tasks: `ssh_exec`, `ssh_multi_exec`, `ssh_exec_async`, `ssh_multi_exec_async`, `ssh_get_task`, `ssh_cancel_task`, `ssh_list_tasks`, `ssh_get_batch`, `ssh_cancel_batch`
  - Files/transfers: `ssh_read_file`, `ssh_write_file`, `ssh_list_dir`, `ssh_file_action`, `ssh_upload_file`, `ssh_upload_file_async`, `ssh_download_file`, `ssh_transfer_file`, `ssh_transfer_file_async`
  - Telemetry: `ssh_get_telemetry`
- **SSH & SFTP REST API**: Execute remote commands and fetch telemetry directly over HTTP endpoints (`/api/ssh/exec`, `/api/ssh/multi-exec`, `/api/ssh/telemetry`), plus stateless direct SFTP endpoints under `/api/ssh/sftp/*`. The browser file drawer uses HTTP `/api/sftp/*` endpoints bound to the active terminal connection via `conn_id`.
- **MCP Security Guardrails & Persistent Audit Log**: Dangerous-command regex inspection blocks catastrophic commands (for example `rm -rf /`, `mkfs`, forkbombs, and raw partition writes) unless `MCP_ALLOW_DANGEROUS=true`. Tool invocations are persisted in SQLite table `mcp_audit_logs` and exposed through `GET /api/mcp/audit` (optional `limit`, default 100) for the live status UI and automation.
- **Universal Mobile & Multi-Device Responsiveness**:
  - **Dynamic Viewport (`100dvh`)**: Mobile address bar and software keyboard adaptation without vertical layout jumping or clipping.
  - **Slide-Over Overlay Drawers**: Left Sidebar and Right SFTP file browser slide over gracefully with dark backdrops and explicit `✕` close buttons, guaranteeing the terminal never gets squeezed on mobile screens.
  - **Mobile Terminal Touch Accessory Key Bar**: On-screen modifier and navigation keys (<kbd>ESC</kbd>, <kbd>TAB</kbd>, <kbd>CTRL</kbd>, <kbd>ALT</kbd>, <kbd>↑</kbd>, <kbd>↓</kbd>, <kbd>←</kbd>, <kbd>→</kbd>, <kbd>|</kbd>, <kbd>~</kbd>, <kbd>/</kbd>, <kbd>-</kbd>, and instant <kbd>^C</kbd> command cancel).
  - **Responsive Top Navbar**: Mobile search toggle (`⚡`) and tools overflow menu (`⋯`) ensure all controls remain accessible on screens $< 640\text{px}$.
- **Dynamic "SFTP Follows Terminal Path"**: The SFTP file drawer automatically tracks the active shell's working directory (`PWD`) in real time, with recursive PTS descendant inspection maintaining path tracking across `sudo -s`, `su -`, and subshells.
- **Restricted Directory UX Hardening**: Graceful HTTP 403 Forbidden handling prevents directory snap-back loops on restricted paths (like `/root`), displaying non-destructive amber warning banners with automatic follow pause and resume.
- **Live Host Telemetry Bar**: Real-time status gauge across the bottom of active terminals monitoring CPU%, RAM%, Disk%, Network RX/TX transfer rates, Uptime, and Load Average via out-of-band `/proc` polling.
- **Interactive Custom File Editor & Visual Diff**: Double-click any remote file in the SFTP drawer to edit it in a custom text editor and save with `Ctrl+S` (or `Cmd+S`), or inspect a side-by-side visual diff. Diff mode shows additions/deletions stats, color-highlighted diff rows, and an editable split view (`Edit Copy`) that updates the diff live.
- **In-Tab HTML5 RDP**: Connect to Windows machines directly within browser tabs with clipboard synchronization and `.rdp` file parsing.
- **Dual Configuration Ingestion**: Upload or mount both standard OpenSSH `~/.ssh/config` files and `MobaXterm.ini` / `.mxtsessions` bookmark trees with automatic credential and folder extraction.
- **Sidebar Organization & QoL**:
  - **Bulk Categorization & Selection Mode**: Checkbox selection mode with category-level "Select All" and filter-based quick selection allows moving dozens of sessions into any existing or new category in a single atomic SQLite transaction, alongside batch deletion safety.
  - **Category Autocomplete Combobox**: Search or select existing categories directly when creating or editing sessions, with live filtering and on-the-fly category creation.
  - **Duplicate / Clone**: Instantly clone existing sessions as starting templates with a single click.
  - **Inline Folder Renaming**: Rename category folders in-place with instant database persistence.
  - **Native Drag-and-Drop**: Re-order category folders and sessions within or across folders using HTML5 Drag-and-Drop (zero external drag libraries).
  - **Dedicated Action Row**: Session actions (Connect, Clone, Edit, Delete) reside on a dedicated row underneath session info, giving 100% horizontal width to host names and credentials.
  - **Session Deletion Safety & Undo**: Themed confirmation modal with active tab warnings and a 5-second countdown Undo toast notification banner.
- **Automatic SQLite Deduplication Migration**: Automatically migrates and cleans legacy duplicate session entries on server startup.
- **Independent Save & Connect**: Save session configurations to SQLite without launching a connection tab, or click Connect to save in the background and connect immediately. Validates minimum required fields (`name` and `host`) before enabling.
- **Built-in Security**:
  - **Authentication enabled by default**: Explicit `AUTH_USER` + `AUTH_PASSWORD` enables constant-time HTTP Basic Auth, or a fresh install bootstraps a bcrypt-hashed admin password stored in SQLite. `/api/health` is always exempt; `AUTH_DISABLED=true` disables auth behind an authenticating proxy with a startup warning.
  - **API Access Tokens**: Store, list, rotate, and delete hashed API tokens with expiry and fine-grained permission scopes (`admin`, `mcp:read`, `mcp:write`, `ssh:exec`, `sftp:read`, `sftp:write`, `sessions:read`, `sessions:write`, `audit:read`). Tokens may authenticate with a Bearer header or query parameter.
  - **Encrypted credentials at rest**: Session passwords, private keys, and passphrases are sealed in SQLite with authenticated AES-256-GCM (`enc:v1:`). The encryption key comes from `BINOME_SECRET_KEY`, `BINOME_SECRET_KEY_FILE`, or an auto-generated `<db dir>/secret.key` (`0600`).
  - **Optional SSL/TLS (HTTPS/WSS)**: When `ENABLE_TLS=true`, Binôme serves HTTPS/WSS using custom `TLS_CERT` / `TLS_KEY` PEM files when both are supplied, or an ephemeral ECDSA P-256 self-signed certificate otherwise. TLS is disabled by default.
  - **Container Hardening**: Runs as a dedicated non-root `binome` user (`UID 1000`) inside Alpine Linux.

---

## Repository & Published Image

- **GitHub repository:** [github.com/sboka/binome](https://github.com/sboka/binome)
- **GHCR image:** `ghcr.io/sboka/binome:latest`. CI publishes `latest` on pushes to `main` and on `v*` tag pushes. CI derives the image name from `GITHUB_REPOSITORY` (lowercased), so repository `sboka/binome` resolves to the image path shown above.
- **Before pulling:** set the GHCR package visibility to public. If you fork or rename the repository, update the image identifier in `docker-compose.yml`; CI automatically derives its image name from `GITHUB_REPOSITORY`.

## Quick Start

### 1. Launch with Docker Compose

The compose file builds a self-contained local image tagged `ghcr.io/sboka/binome:latest`:

```bash
docker compose up -d --build
```

Alternatively, run the published multi-architecture image from GHCR (`linux/amd64` and `linux/arm64`) on a Docker host after the package is public. A fresh checkout requires Docker only; Node 22 and Go 1.24 run inside the multi-stage build.

### 2. Access Binôme

- The container listens on `PORT` (default `8080`).
- The repository compose file publishes `8080:8080`, so the default URLs are:
  - **HTTP**: `http://<server-ip>:8080`
  - **HTTPS (if TLS enabled)**: `https://<server-ip>:8080`
- If you use the secure compose mapping `8443:8080` below, the host-published port is `8443`; use that port in browser and MCP URLs. The container still listens on `8080`.
- Authentication is enabled by default. Use the bootstrap credentials printed in `docker logs` on first start, or configure static Basic Auth credentials.
- The Docker image sets `DB_PATH=/data/binome.db`. A native binary defaults to `data/binome.db`.

---

## Authentication, API Tokens & Secrets

HTTP authentication is enabled by default unless `AUTH_DISABLED=true`. `/api/health` is always unauthenticated for container health probes.

### Authentication modes

- **First-run bootstrap (default when `AUTH_PASSWORD` is empty)**: Binôme creates or loads username/password credentials in SQLite. On a fresh database it generates a password, stores only the bcrypt hash, and prints the username and password once in server logs. The banner bypasses `LOG_LEVEL` so the password is not suppressed; save it immediately because it is not shown again. Later starts load the stored credentials without printing them.
  - Effective bootstrap username is `AUTH_USER` if non-empty, otherwise the stored admin username, otherwise `admin`.
- **Explicit static environment credentials**: Set non-empty `AUTH_PASSWORD` (and optionally `AUTH_USER`; username defaults to `admin` if omitted). Requests must supply a standard `Authorization: Basic ...` header; username and password are compared in constant time.
  - `AUTH_USER` alone without `AUTH_PASSWORD` does not enable static credentials; without a password the bootstrap/DB mode is used.
- **Disabled authentication**: Set `AUTH_DISABLED=true` to permit unauthenticated access. Intended for deployment behind Authelia, Authentik, Tailscale, or another authenticating reverse proxy; startup logs a security warning. This takes precedence over configured credentials.
- **Admin password override**: `POST /api/auth/password` requires admin authentication/scope with JSON `{"username":"admin","new_password":"..."}`. The new password must be at least 8 characters; endpoint examples below show a longer password.

### API access tokens

API tokens are alternatives to Basic Auth for MCP agents and automation. The raw token is returned only when created or rotated; SQLite stores token hashes and prefixes.

- `GET /api/tokens` — list tokens (requires `admin`)
- `POST /api/tokens` — create a token (requires `admin`); request JSON fields: `name`, `permissions` (array of scope names), and optional `expires_in_days`. Scope names are not validated on creation; unrecognized names are stored but grant no access.
- `POST /api/tokens/{id}/rotate` — invalidate the old secret and return a new one-time `raw_token` (requires `admin`)
- `DELETE /api/tokens/{id}` — permanently delete a token (requires `admin`)

Requests authenticate with `Authorization: Bearer <api-token>` or `?token=<api-token>`. Recognized permission scopes are:

- `admin` — unrestricted access to all endpoints (including token management and password changes)
- `mcp:read`, `mcp:write` — MCP read/write tools and corresponding REST access
- `ssh:exec` — command execution over SSH/REST
- `sftp:read`, `sftp:write` — SFTP browse/read and write/modify/upload operations
- `sessions:read`, `sessions:write` — view or mutate saved sessions and folders
- `audit:read` — read the persisted audit trail

For MCP tools, a token must have at least one of the tool's required scopes (or `admin`); `mcp:read` covers read-side tools and `mcp:write` covers write/execute-side tools, so `admin` or `mcp:read` + `mcp:write` is the simplest full-tool configuration. REST endpoints check their specific scopes; `admin` is unrestricted. Tokens with no permissions—or only unrecognized scope names—will not authorize tool or REST operations.

Host-to-host transfers (`ssh_transfer_file`, `ssh_transfer_file_async`, and `POST /api/ssh/sftp/transfer`) require both destination-write and source-read authorization: destination access is authorized with `mcp:write`, `sftp:write`, or `admin`, then a source-read guard requires `mcp:read`, `mcp:write`, `sftp:read`, or `admin`. A token with only `sftp:write` cannot read the source host and fails the transfer with `permission denied` (REST returns HTTP 403).

For SSE MCP clients, put the token on the SSE URL (`?token=<api-token>`). Binôme propagates it into the initial `POST /mcp/message` endpoint event URL so clients that cannot set an Authorization header still authenticate message requests.

### Credentials encryption at rest

Session passwords, private keys, and passphrases stored in SQLite are encrypted with authenticated AES-256-GCM using the format prefix `enc:v1:`. Legacy plaintext values are still readable until encrypted.

Key resolution order (first match wins):

1. `BINOME_SECRET_KEY` — raw key material as a 32-byte base64/hex value, or arbitrary passphrase stretched with scrypt
2. `BINOME_SECRET_KEY_FILE` — path to a file containing the key material (for example a Docker secret)
3. `<db directory>/secret.key` — auto-generated on first start with `0600` permissions

Changing or losing the key can make existing encrypted fields undecryptable; preserve the key across container restarts and database backups.

---

## AI Agent Integration (Model Context Protocol / MCP)

Binôme natively functions as an SSH & SFTP MCP Server, allowing autonomous AI agents (Claude Desktop, Antigravity, Cursor, etc.) to discover saved hosts, run commands, execute scripts, and manage files over MCP transports.

### Available MCP Endpoints and Modes

- **Server-Sent Events (SSE) stream**: `GET /mcp/sse`
  - Authenticated clients should append `?token=<api-token>` when Bearer headers cannot be configured.
- **SSE message endpoint**: `POST /mcp/message?sessionId=<session-id>`
  - The SSE stream emits an `event: endpoint` with the session-specific message URL; token query auth is propagated when supplied.
- **Streamable HTTP JSON-RPC 2.0**: `POST /mcp`
- **Stdio mode**:
  - CLI subcommand: `binome mcp`
  - Flag: `binome -mcp-stdio`
  - Docker exec: `/app/binome mcp`
  - `binome serve` starts HTTP mode by default, unless `-mcp-stdio` or `MCP_STDIO=true` forces stdio mode.

### Connecting AI Clients

#### 1. Claude Desktop / Antigravity / Cursor (SSE over LAN / Tailscale)

Add to your client's MCP configuration (`claude_desktop_config.json` or `mcp_servers.json`):

```json
{
  "mcpServers": {
    "binome-ssh": {
      "url": "https://<server-ip>:8080/mcp/sse?token=<api-token>"
    }
  }
}
```

- Use `http` when TLS is not enabled; `https` requires `ENABLE_TLS=true`.
- `8080` is the container port. If the host publishes `8443:8080`, replace `8080` with `8443`.
- Use an API token with the necessary scopes (for example `admin`, or the required `mcp:*` / SSH / SFTP / sessions scopes). Omit the query parameter only when authentication is disabled.

#### 2. Stdio Mode via Docker Exec

```json
{
  "mcpServers": {
    "binome-ssh": {
      "command": "docker",
      "args": ["exec", "-i", "binome", "/app/binome", "mcp"]
    }
  }
}
```

The flag equivalent is `/app/binome -mcp-stdio`. Set `MCP_STDIO=true` for direct pipe execution when invoking `/app/binome` without a subcommand.

#### 3. Antigravity (`agy`) Resilient Stdio-to-HTTP Wrapper (Self-Signed TLS & Retries)

For remote LAN/homelab Binôme instances behind self-signed HTTPS certificates, use the standard-library-only Python 3 passthrough wrapper in `scripts/mcp/binome_mcp_passthrough.py`:

```json
{
  "mcpServers": {
    "binome-remote": {
      "command": "python",
      "args": ["/path/to/binome/scripts/mcp/binome_mcp_passthrough.py"],
      "env": {
        "BINOME_MCP_URL": "https://<server-ip>:8080/mcp",
        "BINOME_API_TOKEN": "<your-binome-api-token>",
        "BINOME_TLS_INSECURE": "1",
        "BINOME_TIMEOUT": "120"
      }
    }
  }
}
```

- Use `http` if TLS is disabled; replace `8080` with the host-published port when remapped (for example `8443`).
- The wrapper uses only Python 3 standard-library modules and supports self-signed TLS (`BINOME_TLS_INSECURE=1`) plus retries/timeout.
- `BINOME_TIMEOUT` controls timeout seconds.

### Registered MCP Tool Suite

| Tool Name | Key Parameters | Description |
| :--- | :--- | :--- |
| `ssh_list_hosts` | `folder?`, `tag?` | List saved sessions with credentials masked |
| `ssh_get_host_info` | `host_or_id` | Retrieve detailed configuration metadata for a saved session |
| `ssh_onboard_host` | `name`, `host`, optional `username`, `password`, `key_path`/`key_content`/`passphrase`, `protocol?`, `port?`, `folder?`, `tags?` | Idempotently register or update a host session in Binôme |
| `ssh_exec` | `host_or_id`, `command`, `cwd?`, `timeout_seconds?` | Execute a non-interactive shell command (sync timeout up to 1800s) |
| `ssh_multi_exec` | `command`, fleet selector `hosts?`/`folder?`/`tag?`, `cwd?`, `timeout_seconds?` | Execute one command in parallel across selected SSH hosts |
| `ssh_exec_async` | `host_or_id`, `command`, `cwd?`, `timeout_seconds?` | Launch a detached background task via `nohup`, returning `task_id`, remote PID, and output path |
| `ssh_multi_exec_async` | fleet selector `hosts?`/`folder?`/`tag?`, `command`, `cwd?`, `timeout_seconds?`, `max_concurrency?` | Launch detached tasks across multiple hosts and return a `batch_id` with per-host task IDs |
| `ssh_get_task` | `task_id`, `host_or_id?` (required for exec async tasks), `max_bytes?` | Poll an async exec or transfer task for status, progress, SHA-256, and output tail |
| `ssh_cancel_task` | `task_id`, `host_or_id?` (required for exec async tasks) | Cancel a running async exec task by remote PID, or abort/clean up a transfer task |
| `ssh_list_tasks` | `limit?` | List recent async exec and transfer tasks with status, host, progress, and exit codes |
| `ssh_get_batch` | `batch_id`, `max_bytes?`, `max_concurrency?` | Poll aggregate status and per-host progress for a multi-host async batch |
| `ssh_cancel_batch` | `batch_id`, `max_concurrency?` | Cancel all still-running tasks in a batch (SIGTERM, then SIGKILL) |
| `ssh_read_file` | `host_or_id`, `path`, optional `max_bytes?` (default 1 MiB / 1,048,576), `offset?`, `length?` | Read remote text or a byte range via SFTP; `length` overrides `max_bytes` when greater than 0 and is capped at 16 MiB. Response includes `bytes_returned`, `offset`, `size`, `is_truncated`, and `content` |
| `ssh_write_file` | `host_or_id`, `path`, `content`, optional `backup?` (default `true`) | Write or overwrite a remote text file via SFTP; when `backup` is true, copies any existing file at `path` to `path.bak` before writing. `mode` and `create_dirs` are not supported |
| `ssh_list_dir` | `host_or_id`, `path?` | List files and subdirectories in a remote directory via SFTP |
| `ssh_file_action` | `host_or_id`, `action` (`mkdir`/`touch`/`delete`/`rename`/`chmod`), `path`, and action-specific options such as `new_path`/`mode` | Remote SFTP file management operations |
| `ssh_upload_file` | `host_or_id`, `remote_path`, `source_url` or `content_base64`, optional `overwrite?`, `backup?`, `mode?`, `create_dirs?`, `max_bytes?` | Binary-safe streaming SFTP upload with SHA-256 verification and O(1) `.bak` replace when overwriting |
| `ssh_upload_file_async` | same upload source/destination options | Background streaming SFTP upload returning a `task_id` for progress polling/cancellation |
| `ssh_download_file` | `host_or_id`, `remote_path`, `max_bytes?` | Binary-safe inline SFTP download (`content_base64` plus SHA-256), capped at 16 MiB or configured server transfer cap; REST streaming handles larger downloads |
| `ssh_transfer_file` | `src_host`, `src_path`, `dst_host`, `dst_path`, optional `overwrite?`, `backup?`, `mode?`, `create_dirs?`, `max_bytes?` | Host-to-host streaming SFTP transfer with dual SHA-256 verification; requires destination-write and source-read authorization |
| `ssh_transfer_file_async` | same host-to-host source/destination options | Background host-to-host transfer returning a `task_id` for polling/cancellation; requires the same destination-write and source-read authorization |
| `ssh_get_telemetry` | `host_or_id` | Live CPU%, RAM, Disk, Network RX/TX rates, Load Average, and Uptime |
| `ssh_list_known_hosts` | no required parameters | List trusted TOFU SSH host public keys and fingerprints |
| `ssh_forget_host_key` | `host_or_id`, optional `port?` | Remove a trusted SSH host key so the next connection re-learns it |

### Direct REST API Endpoints

For automation scripts that prefer HTTP over MCP:

| Endpoint | Purpose |
| :--- | :--- |
| `POST /api/ssh/exec` | Execute a command on a saved host, e.g. `{"host_or_id":"rpi-gateway","command":"uptime"}` |
| `POST /api/ssh/multi-exec` | Parallel fleet command execution |
| `GET /api/ssh/telemetry?host=<host-or-id>` | Live CPU/RAM/disk/network/load telemetry |
| `GET /api/ssh/sftp/list`, `GET /api/ssh/sftp/read` | Stateless direct SFTP browse/read by host |
| `POST /api/ssh/sftp/write`, `POST /api/ssh/sftp/action` | Stateless direct SFTP write or mkdir/touch/delete/rename/chmod |
| `POST /api/ssh/sftp/upload`, `GET /api/ssh/sftp/download`, `POST /api/ssh/sftp/transfer` | Streaming upload/download and host-to-host transfers with SHA-256 verification; transfers require destination-write and source-read authorization |
| `GET /api/sftp/{list,read,download,download-zip}`, `POST /api/sftp/{write,upload,action}` | Browser file-drawer SFTP endpoints bound to the active terminal connection via `conn_id` |
| `GET /api/mcp/tools` | Registered MCP tool schema catalogue |
| `GET /api/mcp/audit?limit=N` | Persisted SQLite audit log (default limit 100) |
| `GET/POST/DELETE /api/tokens...`, `POST /api/auth/password` | Token management and admin password override (admin scope; see Authentication section) |

All API endpoints except `/api/health` use the configured authentication mode. API tokens enforce the scopes described in the Authentication section; host-to-host SFTP transfers require both destination-write and source-read authorization.

---

## Configuration & Environment Variables

| Variable | Default | Description |
| :--- | :--- | :--- |
| `PORT` | `8080` | HTTP / HTTPS server listening port |
| `HOST` | `0.0.0.0` | Bind host address |
| `DB_PATH` | `data/binome.db` (native); `/data/binome.db` in image/compose | SQLite database path for sessions, settings, tokens, audit logs, and auth credentials |
| `ENABLE_TLS` | `false` | Set to `true` to enable HTTPS/WSS. When enabled, Binôme uses `TLS_CERT` + `TLS_KEY` if both are supplied, otherwise generates an ephemeral self-signed certificate. When `false`, TLS is disabled |
| `TLS_CERT` | *(empty)* | Path to custom TLS certificate file (PEM format); used only when `TLS_KEY` is also set |
| `TLS_KEY` | *(empty)* | Path to custom TLS private key file (PEM format); used only when `TLS_CERT` is also set |
| `LOG_LEVEL` | `info` | Console log level: `off`, `error`, `warn`, `info`, or `debug` |
| `AUTH_USER` | *(empty)* | Optional username for explicit static Basic Auth; defaults to `admin` when `AUTH_PASSWORD` is set. In bootstrap mode it supplies the username or falls back to stored/admin |
| `AUTH_PASSWORD` | *(empty)* | When non-empty, enables static HTTP Basic Auth. When empty, the fresh-install bootstrap generates/stores a bcrypt admin password and prints it once |
| `AUTH_DISABLED` | `false` | Set `true` to disable HTTP authentication entirely (use behind an authenticating reverse proxy; logs a warning) |
| `MCP_STDIO` | `false` | Run as a stdio MCP server; equivalent to `binome mcp` or `-mcp-stdio` |
| `MCP_READ_ONLY` | `false` | Restrict MCP and SSH REST tools to read-only operations |
| `MCP_ALLOW_DANGEROUS` | `false` | When `true`, disables the default dangerous-command guardrail blacklist. Default `false` keeps guardrails active |
| `MCP_MAX_TRANSFER_BYTES` | `0` | Optional maximum bytes per streaming SFTP transfer; `0` means unlimited |
| `BINOME_SECRET_KEY` | *(empty)* | AES-256-GCM key material (32-byte base64/hex) or passphrase stretched with scrypt; highest-priority key source |
| `BINOME_SECRET_KEY_FILE` | *(empty)* | Path to file containing encryption key material; used if `BINOME_SECRET_KEY` is unset |

### CLI Flags and Subcommands

```bash
binome                    # Start HTTP server with environment/flag defaults
binome serve [flags]      # Subcommand alias for HTTP mode (unless stdio is forced)
binome mcp [flags]        # Run MCP server over stdio
binome -mcp-stdio         # Run MCP server over stdio
binome -version           # Print version and commit and exit
```

| Flag | Environment equivalent | Notes |
| :--- | :--- | :--- |
| `-port` | `PORT` | Default `8080` |
| `-host` | `HOST` | Default `0.0.0.0` |
| `-db` | `DB_PATH` | Native default `data/binome.db` |
| `-tls` | `ENABLE_TLS` | Boolean flag |
| `-log-level` | `LOG_LEVEL` | Invalid levels fail startup |
| `-tls-cert` | `TLS_CERT` | Custom PEM certificate |
| `-tls-key` | `TLS_KEY` | Custom PEM key |
| `-auth-user` | `AUTH_USER` | Static auth username |
| `-auth-pass` | `AUTH_PASSWORD` | Static auth password |
| `-auth-disabled` | `AUTH_DISABLED` | Disables auth |
| `-mcp-stdio` | `MCP_STDIO` | Forces stdio MCP mode |
| `-mcp-read-only` | `MCP_READ_ONLY` | Read-only tool guardrails |
| `-mcp-allow-dangerous` | `MCP_ALLOW_DANGEROUS` | Disables dangerous-command blacklist |
| `-mcp-max-transfer-bytes` | `MCP_MAX_TRANSFER_BYTES` | `0` = unlimited streaming |
| `-version` | — | Print version and exit |

The native MCP server and REST endpoints are always registered, guardrails are controlled by `MCP_ALLOW_DANGEROUS` / `MCP_READ_ONLY`, and audit records are always persisted in SQLite (`mcp_audit_logs`).

### Example Secure `docker-compose.yml`

This example maps host port `8443` to container port `8080`, enables TLS, and uses explicit Basic Auth credentials. If you omit the auth credentials, Binôme bootstraps an admin password and prints it once in `docker logs`.

```yaml
services:
  binome:
    image: ghcr.io/sboka/binome:latest
    container_name: binome
    restart: unless-stopped
    ports:
      - "8443:8080"
    environment:
      - PORT=8080
      - HOST=0.0.0.0
      - DB_PATH=/data/binome.db
      - AUTH_USER=admin
      - AUTH_PASSWORD=StrongPasswordHere123
      - ENABLE_TLS=true
      - MCP_READ_ONLY=false        # optional; true restricts tools to reads
      - MCP_ALLOW_DANGEROUS=false  # optional; true disables the safety blacklist
      - MCP_MAX_TRANSFER_BYTES=0   # optional; 0 = unlimited
    volumes:
      - binome_data:/data

volumes:
  binome_data:
```

Use `https://<server-ip>:8443` in browser and MCP URLs with this mapping. With `ENABLE_TLS=true`, Binôme uses custom `TLS_CERT`/`TLS_KEY` PEM files only when both are supplied; otherwise it generates an ephemeral self-signed certificate. Encryption at rest uses a generated `/data/secret.key` unless you supply `BINOME_SECRET_KEY` or `BINOME_SECRET_KEY_FILE` to keep the key outside the database volume.

---

## Architecture

```
binome/
├── cmd/binome/          # Single static Go binary entrypoint (Web server, `mcp` subcommand, `-mcp-stdio`)
├── internal/
│   ├── api/              # REST CRUD endpoints, Auth & API token middleware, TLS, WebSocket multiplexer
│   ├── db/               # Embedded SQLite (modernc.org/sqlite, pure Go, WAL mode); sessions, audit, tokens, auth
│   ├── export/          # SSH config, MobaXterm ini, and JSON backup exporters
│   ├── logging/          # LOG_LEVEL threshold filtering helpers
│   ├── mcp/              # Native SSH MCP server (Stdio, SSE, HTTP), Guardrails & SQLite audit
│   ├── model/            # Session, configuration, principal, and API token models
│   ├── parsers/          # OpenSSH ~/.ssh/config & MobaXterm.ini dual parsers
│   ├── rdp/              # RDCleanPath ASN.1 codec and WebSocket-to-TLS relay bridge
│   ├── secrets/          # AES-256-GCM credential cipher and key-file management
│   ├── sftp/             # Native Go SFTP client and streaming zip archiver
│   ├── ssh/              # PTY manager, OSC 7/0/2 parser, subshell PTS tracer
│   ├── telemetry/        # Out-of-band /proc metric poller (CPU, RAM, Disk, Net)
│   └── version/          # Build metadata version/commit helpers
├── web/                  # Vue 3 + Tailwind CSS + xterm.js SPA; `dist` embedded via web/embed.go
├── Dockerfile            # Multi-stage Alpine container build (Node 22, Go 1.24, Alpine 3.20)
└── docker-compose.yml    # Local production Docker Compose orchestration
```

---

## Verification & Tests

The Go server embeds `web/dist` via `web/embed.go`, so build the frontend before running Go checks/tests from a fresh checkout. CI uses Node 22 (`npm ci --no-audit --no-fund` + `npm run build`).

```bash
cd web
npm ci --no-audit --no-fund
npm run build
cd ..
go vet ./...
go test -v ./...
```

Without a built `web/dist`, Go compilation/tests can fail at the embed step. Run tests locally with Node 22 available for the frontend build; `go vet` and `go test` cover parsers, database/secrets, SSH, SFTP, RDP, API, and MCP packages.

---

## CI/CD & GitHub Container Registry

Binôme uses GitHub Actions ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)) with GitHub-hosted runners:

- **Test gate**: builds `web/dist` with Node 22 (`npm ci` + `npm run build`), then runs `go vet ./...` and `go test ./...`; any failure stops image publishing.
- **Multi-arch image**: QEMU + Buildx builds `linux/amd64` and `linux/arm64` from the self-contained Dockerfile. Pushes on `main` and `v*` tags publish to GHCR; pull requests perform dry builds only.
- **Tag policy**: CI derives image tags from the pushed ref and does not auto-create version tags. A manual `v*` tag (recommended initial: `v0.3.0`) publishes semver tags plus `latest` and creates a GitHub release.
- **GHCR visibility**: set package visibility to public once so `docker compose pull` / `docker run` works without registry auth.

### Image tags

| Trigger | Published tags |
| :--- | :--- |
| Push to `main` | `latest`, `main` |
| Push tag `vX.Y.Z` | `vX.Y.Z`, `X.Y.Z`, `X.Y`, `latest` |
| Pull request | Dry build / label metadata only (no registry push) |

The workflow creates a GitHub release once per `v*` tag with generated release notes and skips the release step when it already exists. Image tag metadata is configured in `.github/workflows/ci.yml`.

---

## License

MIT. See [`LICENSE`](../LICENSE).
