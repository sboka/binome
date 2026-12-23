# Binôme Testing Guide

Testing is organized in five layers. CI runs L1/L2 on every push; live multi-container
E2E passes use the scripts under `scripts/e2e/`.

| Layer | Runs against | What it proves |
|---|---|---|
| **L1 Unit** | in-process functions | parsers, crypto, auth, DB, audit, telemetry and OSC7 logic |
| **L2 Component integration** | in-process mock SSH server | Go-to-Go dials through MCP/SSH/SFTP paths without external hosts |
| **L3 Browser UI + security** | `binome-e2e` container, no reachable hosts | UI paths, auth gates, credential masking, encrypted storage, token scopes, teardown |
| **L4 Live full-stack browser** | app container + Alpine `sshd` target on an isolated Docker network | live PTY, SFTP, telemetry, TOFU host keys, Retry, multi-exec, Quick Connect |
| **L5 Live MCP transport** | app + live target over HTTP, SSE and stdio | MCP discovery, scoped tools, guardrails, audit trail, async tasks and file transfer |

## 1. Local checks (CI gate)

```sh
cd web && npm ci --no-audit --no-fund && npm run build
go vet ./...
go test ./...
```

`go test ./...` covers L1/L2: parsers, crypto/secrets, auth, database and at-rest
encryption, audit, telemetry polling and OSC7 parsing, MCP JSON-RPC lifecycle/discovery,
mock-server SSH exec and multi-exec, fleet concurrency, host-key TOFU/forget, keepalive,
SFTP service operations, and streaming transfer behavior.

The CI test job in `.github/workflows/ci.yml` runs the frontend build, `go vet`, and
`go test`.

## 2. MCP catalog (24 tools)

The current server exposes 24 tools, grouped by purpose:

- **Discovery / onboarding:** `ssh_list_hosts`, `ssh_get_host_info`, `ssh_onboard_host`
- **Execution / async tasks:** `ssh_exec`, `ssh_exec_async`, `ssh_multi_exec`,
  `ssh_multi_exec_async`, `ssh_get_task`, `ssh_cancel_task`, `ssh_list_tasks`,
  `ssh_get_batch`, `ssh_cancel_batch`
- **Files:** `ssh_read_file`, `ssh_write_file`, `ssh_upload_file`, `ssh_upload_file_async`,
  `ssh_download_file`, `ssh_transfer_file`, `ssh_transfer_file_async`, `ssh_list_dir`,
  `ssh_file_action`
- **Telemetry / host keys:** `ssh_get_telemetry`, `ssh_list_known_hosts`,
  `ssh_forget_host_key`

Scope enforcement and dangerous-command guardrails apply across MCP transports, with
results recorded in the audit log. Transfer tools and REST endpoints are summarized in
README; remaining transfer limitations are tracked in `docs/KNOWN_ISSUES.md`.

## 3. L3 — browser UI + security E2E

```sh
scripts/e2e/app-e2e.sh
```

The script builds a small `binome-e2e` container and runs the app against an isolated
`/data` volume with authentication enabled (bootstrap password captured from container
logs). With no reachable remote hosts, verify:

- **Security gates:** 401 on protected routes; bootstrap password flow; credential masking
  (`********`) in edit surfaces; plaintext absent from SQLite/WAL (`enc:v1:` AES-256-GCM);
  scoped token creation with one-time reveal; audit rows redacted; teardown cleanup.
- **UI paths:** navbar controls, sidebar search/folders/selection/bulk move, session and
  folder context menus, Session/Import/Export/MCP/CodeEditor modals, terminal layouts,
  Retry and Quick Connect, SFTP drawer states, telemetry bar, and RDP defaults.

## 4. L4 — live full-stack browser E2E

```sh
scripts/e2e/app-e2e.sh
scripts/e2e/target-ssh.sh
```

Run the app and target containers on the same Docker network. The target recipe uses
Alpine + OpenSSH with `sshd` on port `2222`, password user `pwuser` (`e2epw`), a pubkey
`keyuser`, and `/sftpbox` fixtures. Host keys are pinned via TOFU.

Seed representative sessions (password host, key host, dead host, cluster pair) and
exercise the browser flow:

1. Password connection: live PTY echo, command output, prompt return, and `exit`.
2. Timeout clamp behavior (long-running command remains covered at L2 as well).
3. SFTP drawer: list/read/write/upload/download/zip/action on `/sftpbox`.
4. Telemetry bar shows live CPU/RAM/disk/network/load/uptime values.
5. Known hosts: pin row, Forget Key, reconnect and re-pin with TOFU mismatch visibility.
6. Dead-host Retry path returns a usable error panel.
7. Multi-exec broadcast sends input/output to both cluster tabs.
8. Key auth connects via uploaded identity and syncs SFTP to the home path.
9. Quick Connect handles credential-less input, auth failure without crashing, and live
   prompt flow when credentials are supplied.

## 5. L5 — live MCP transport E2E

Use the same L4 containers and verify the agent surface across all transports:

- Streamable HTTP: `POST /mcp` (and `/mcp/message`)
- SSE: `GET /mcp/sse?token=...`
- stdio: `binome mcp --db /data/binome.db`

Drivers under `scripts/e2e/` include `l5-run.mjs`, `mcp-sse-client.mjs`,
`l5-transfer.mjs`, `l5-async-detached.mjs`, `l5-async-quoting.mjs`, `l5-async.mjs`, and
`guardrail-check.mjs`.

Policy gates to verify:

- Read-only token is denied on exec/write/file-action tools and the denial is audited.
- Dangerous-command guardrails block root deletion and mark audit status.
- `tools/list` reports the full 24-tool catalog on all three transports.
- stdio handshake and calls work against the same database as HTTP/SSE.
- Async exec upload/download/transfer tasks can be polled and cancelled; remote-detached
  exec tasks survive app restarts.
- Upload/download/host-to-host transfers verify SHA-256, atomic replacement, `.bak`
  backup behavior, mode/directory creation, and scope enforcement.

## 6. Hardening opportunities

- Add a small L3 smoke gate to `.github/workflows/ci.yml` (health, login, session create).
- Keep browser Playwright checks and live transport drivers organized under
  `scripts/e2e/` rather than per-session scripts.
- Re-run L4/L5 against current `main` after feature changes affecting SSH, SFTP, or MCP.
