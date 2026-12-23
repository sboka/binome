# Known Issues & Feature Backlog

Known limitations and deferred enhancements tracked for Binôme.

## Platform Limitations (Low Priority)

1. **Windows shell CWD tracking, telemetry, and `ssh_exec_async` are POSIX-only**
   - **Files:** `internal/ssh/session.go` (`parseCwdFromStream`),
     `internal/telemetry/poller.go`, `internal/mcp/tasks.go`
   - **Notes:**
     - `parseCwdFromStream` matches POSIX prompt/OSC paths starting with `/` or `~`; it
       does not parse `PS C:\...>` or `C:\...>`.
     - Telemetry polling reads Linux `/proc` and `df -P -k /`; Windows targets get
       zeroed metrics gracefully.
     - `ssh_exec_async` uses POSIX `nohup sh -c` + `kill -0` (Linux/macOS/WSL targets);
       Windows async execution would require a PowerShell/`Start-Process` backend.

## Feature Backlog (Low Priority)

- **Option B — opt-in server-local transfer staging (`upload_path` / `download_path`)**
  - **Priority:** Low; deferred in favor of the pure zero-disk gateway.
  - **Useful for:** local `binome mcp` stdio deployments on a workstation, or containers
    intentionally mounting a shared NAS/NFS volume.
  - **Guardrails if implemented:** disabled by default in HTTP/SSE mode unless
    `--mcp-transfer-dir` / `MCP_TRANSFER_DIR` is configured; symlink-safe root confinement
    (`filepath.EvalSymlinks` on the deepest existing ancestor); atomic local temp-file
    writes with cleanup on error/cancel.

## Transfer Limitations (Low Priority / By Design)

1. **Inline MCP transfer payloads are capped at 16 MiB**
   - `ssh_upload_file` / `ssh_upload_file_async` with `content_base64`, and
     `ssh_download_file` returning `content_base64`, are limited by the inline payload
     cap.
   - For larger files, use `source_url` uploads or the streaming
     `POST /api/ssh/sftp/upload` / `GET /api/ssh/sftp/download` endpoints.
   - No Binôme-side staging disk is used; large transfers are streamed in memory/pipe.

2. **Best-effort upload rollback can leave remote artifacts**
   - If the backup rename, commit, or cleanup path fails, `.binome-tmp-*` or `.bak`
     artifacts may remain on the remote target even though the upload returns an error.
