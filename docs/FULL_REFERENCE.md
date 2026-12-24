# Binôme: Native Web Remote Management & Terminal Suite

An embedded, web-native server management application inspired by the MobaXterm workflow—tabbed terminals, real-time "SFTP follows terminal path" tracking, live host telemetry, integrated code editing and visual diffing, in-tab RDP, and configuration import—plus a native Model Context Protocol (MCP) server for AI agents and mobile responsiveness. It ships as a single standalone Go binary or multi-stage Alpine container with the Vue 3 SPA embedded and pure-Go SQLite, requiring no Wine, X11, or external sidecars.

---

## Key Features

- **Tabbed Terminals**: `xterm.js` terminal tabs with persistent DOM mounting, split views (single, vertical, horizontal, quad grid), and multi-execution command broadcasting.
- **Native SSH Model Context Protocol (MCP) Server**: Full JSON-RPC 2.0 implementation supporting Stdio, Server-Sent Events, and Streamable HTTP with 24 tools covering host discovery/onboarding, trusted host keys, sync/fleet/async command execution, SFTP browsing/transfers, and telemetry (see the [Registered MCP Tool Suite](#registered-mcp-tool-suite) table).
- **SSH & SFTP REST API**: Execute remote commands and fetch telemetry directly over HTTP endpoints (`/api/ssh/exec`, `/api/ssh/multi-exec`, `/api/ssh/telemetry`), plus stateless direct SFTP endpoints under `/api/ssh/sftp/*`. The browser file drawer uses HTTP `/api/sftp/*` endpoints bound to the active terminal connection via `conn_id`.
- **MCP Security Guardrails & Persistent Audit Log**: Dangerous-command regex inspection blocks catastrophic commands (for example `rm -rf /`, `mkfs`, forkbombs, and raw partition writes) unless `MCP_ALLOW_DANGEROUS=true`. Tool invocations are persisted in SQLite table `mcp_audit_logs` and exposed through `GET /api/mcp/audit` (optional `limit`, default 100) for the live status UI and automation.
- **Mobile & Multi-Device Responsiveness**:
  - **Dynamic Viewport (`100dvh`)**: Adapts to mobile address bars and software keyboards without layout jumping or clipping.
  - **Overlay Drawers**: Left Sidebar and Right SFTP file browser slide over with backdrops and `✕` close buttons so the terminal is never squeezed on mobile screens.
  - **Mobile Terminal Touch Accessory Key Bar**: On-screen modifier and navigation keys (<kbd>ESC</kbd>, <kbd>TAB</kbd>, <kbd>CTRL</kbd>, <kbd>ALT</kbd>, <kbd>↑</kbd>, <kbd>↓</kbd>, <kbd>←</kbd>, <kbd>→</kbd>, <kbd>|</kbd>, <kbd>~</kbd>, <kbd>/</kbd>, <kbd>-</kbd>, and instant <kbd>^C</kbd> command cancel).
  - **Responsive Top Navbar**: Mobile search toggle (`⚡`) and tools overflow menu (`⋯`) keep controls accessible on screens $< 640\text{px}$.
- **SFTP Follows Terminal Path**: The SFTP drawer tracks the active shell's `PWD` in real time, with recursive PTS descendant inspection preserving tracking across `sudo -s`, `su -`, and subshells.
- **Restricted Directory Handling**: HTTP 403 Forbidden responses on restricted paths (such as `/root`) show an amber warning banner and pause follow mode instead of looping.
- **Live Host Telemetry Bar**: Status bar across active terminals monitoring CPU%, RAM%, Disk%, Network RX/TX rates, Uptime, and Load Average via out-of-band `/proc` polling.
- **File Editor & Visual Diff**: Double-click any remote file in the SFTP drawer to edit and save (`Ctrl+S` / `Cmd+S`), or inspect a side-by-side visual diff with additions/deletions stats and an editable split view (`Edit Copy`).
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
- **Built-in Security**: Auth enabled by default (bcrypt bootstrap or static Basic Auth), scoped API tokens, AES-256-GCM (`enc:v1:`) credential encryption at rest, optional TLS, and non-root `binome` (`UID 1000`) container execution. See [Authentication, API Tokens & Secrets](#authentication-api-tokens--secrets).

---

## Repository & Published Image

- **GitHub repository:** [github.com/sboka/binome](https://github.com/sboka/binome)
- **GHCR image:** `ghcr.io/sboka/binome:latest` (public multi-arch `linux/amd64` and `linux/arm64`). CI derives the image name from `GITHUB_REPOSITORY` (lowercased); if you fork or rename the repository, update the image identifier in `docker-compose.yml`.

## Quick Start

### 1. Launch with Docker Compose

The compose file builds a self-contained local image tagged `ghcr.io/sboka/binome:latest`:

```bash
docker compose up -d --build
```

Alternatively, pull and run `ghcr.io/sboka/binome:latest` directly from GHCR. Building from source requires Docker only; Node 22 and Go 1.25 run inside the multi-stage build.

### 2. Access Binôme

- The container listens on `PORT` (default `8080`, published as `8080:8080` in `docker-compose.yml`).
- If you remap the host port (for example `8443:8080`), use the host-published port in browser and MCP URLs.
- Authentication is enabled by default (see `docker logs` on first start for bootstrap credentials).
- `DB_PATH` defaults to `/data/binome.db` in Docker and `data/binome.db` for native binaries.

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

Binôme exposes an SSH & SFTP MCP server over SSE, Streamable HTTP, and Stdio:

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

Use `https://` only when `ENABLE_TLS=true`, and use your host-published port if remapped. Omit `?token=...` only when `AUTH_DISABLED=true`.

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
| `POST /api/ssh/sftp/upload`, `GET /api/ssh/sftp/download`, `POST /api/ssh/sftp/transfer` | Streaming upload/download and host-to-host transfers with SHA-256 verification |
| `GET /api/sftp/{list,read,download,download-zip}`, `POST /api/sftp/{write,upload,action}` | Browser file-drawer SFTP endpoints bound to the active terminal connection via `conn_id` |
| `GET /api/mcp/tools` | Registered MCP tool schema catalogue |
| `GET /api/mcp/audit?limit=N` | Persisted SQLite audit log (default limit 100) |
| `GET/POST/DELETE /api/tokens...`, `POST /api/auth/password` | Token management and admin password override (admin scope; see Authentication section) |

All API endpoints except `/api/health` enforce the configured authentication mode and token scopes.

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

This example maps host port `8443` to container port `8080`, enables TLS, and uses explicit Basic Auth credentials (see [Authentication, API Tokens & Secrets](#authentication-api-tokens--secrets) for bootstrap, custom PEM certs, and key overrides).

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

Use `https://<server-ip>:8443` in browser and MCP URLs with this mapping.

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
├── Dockerfile            # Multi-stage Alpine container build (Node 22, Go 1.25, Alpine 3.20)
└── docker-compose.yml    # Local production Docker Compose orchestration
```

---

## Verification & Tests

The Go server embeds `web/dist` via `web/embed.go`, so build the frontend with Node 22 before running `go vet` or `go test` from a fresh checkout:

```bash
cd web
npm ci --no-audit --no-fund
npm run build
cd ..
go vet ./...
go test -v ./...
```

`go vet` and `go test` cover parsers, database/secrets, SSH, SFTP, RDP, API, and MCP packages.

---

## CI/CD & GitHub Container Registry

Binôme uses GitHub Actions ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)) with GitHub-hosted runners:

- **Test gate**: builds `web/dist` with Node 22 (`npm ci` + `npm run build`), then runs `go vet ./...` and `go test ./...`; any failure stops image publishing.
- **Multi-arch image**: QEMU + Buildx builds `linux/amd64` and `linux/arm64` from the self-contained Dockerfile. Pushes on `main` and `v*` tags publish to GHCR; pull requests perform dry builds only.
- **Tag policy**: CI derives image tags from the pushed ref and does not auto-create version tags. Pushing a `v*` tag publishes semver tags plus `latest` and creates a GitHub release.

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
