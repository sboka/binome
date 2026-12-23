#!/usr/bin/env python3
"""Resilient MCP Stdio-to-Streamable-HTTP passthrough for Binôme (Antigravity / agy CLI).

Bridges local MCP stdio JSON-RPC to a remote Binôme `/mcp` endpoint with:
- Target URL from BINOME_MCP_URL (default: http://127.0.0.1:8080/mcp)
- Bearer token auth from BINOME_API_TOKEN
- Optional TLS verification bypass (BINOME_TLS_INSECURE=1 for LAN self-signed certs)
- Request timeout from BINOME_TIMEOUT (default: 120s)
- Automatic SSE / JSON response unwrapping
- Connection-level retries for idempotent discovery calls and clean JSON-RPC error
  reporting so the MCP server process never crashes on transient network errors.
"""

from __future__ import annotations

import json
import os
import ssl
import sys
import time
import urllib.error
import urllib.request
from typing import Any, Optional

DEFAULT_URL = "http://127.0.0.1:8080/mcp"
RETRYABLE_HTTP_CODES = {502, 503, 504}
IDEMPOTENT_METHODS = {"initialize", "tools/list", "resources/list", "prompts/list", "ping"}


def get_env(name: str, default: str = "") -> str:
    val = os.environ.get(name, "").strip()
    return val if val else default


def build_ssl_context(insecure: bool) -> ssl.SSLContext:
    if insecure:
        ctx = ssl.create_default_context()
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
        return ctx
    return ssl.create_default_context()


def extract_json_from_sse(raw_text: str) -> Optional[str]:
    """Extract the last JSON-RPC payload from an SSE response body."""
    last_data: Optional[str] = None
    data_lines: list[str] = []
    for line in raw_text.splitlines():
        if line.startswith("data:"):
            data_lines.append(line[5:].lstrip())
        elif line.strip() == "" and data_lines:
            last_data = "\n".join(data_lines)
            data_lines.clear()
    if data_lines:
        last_data = "\n".join(data_lines)
    return last_data


def post_jsonrpc(
    url: str,
    token: str,
    payload_bytes: bytes,
    ssl_ctx: ssl.SSLContext,
    session_id: Optional[str],
    timeout_s: float,
    allow_retry: bool,
) -> tuple[Optional[dict[str, Any]], Optional[str]]:
    headers = {
        "Content-Type": "application/json",
        "Accept": "application/json, text/event-stream",
    }
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if session_id:
        headers["Mcp-Session-Id"] = session_id

    max_attempts = 3 if allow_retry else 1
    backoff = 0.25
    last_err: Optional[Exception] = None

    for attempt in range(1, max_attempts + 1):
        req = urllib.request.Request(url, data=payload_bytes, headers=headers, method="POST")
        try:
            with urllib.request.urlopen(req, context=ssl_ctx, timeout=timeout_s) as resp:
                new_sid = resp.headers.get("Mcp-Session-Id") or session_id
                ctype = (resp.headers.get("Content-Type") or "").lower()
                body = resp.read().decode("utf-8", errors="replace").strip()
                if not body:
                    return None, new_sid
                if "text/event-stream" in ctype or body.startswith("event:") or body.startswith("data:"):
                    extracted = extract_json_from_sse(body)
                    if not extracted:
                        return None, new_sid
                    return json.loads(extracted), new_sid
                return json.loads(body), new_sid
        except urllib.error.HTTPError as e:
            last_err = e
            if e.code in RETRYABLE_HTTP_CODES and attempt < max_attempts:
                time.sleep(backoff)
                backoff *= 2
                continue
            err_body = ""
            try:
                err_body = e.read().decode("utf-8", errors="replace").strip()
            except Exception:
                pass
            raise RuntimeError(f"HTTP {e.code} {e.reason}: {err_body}") from e
        except (urllib.error.URLError, ConnectionError, OSError) as e:
            last_err = e
            if attempt < max_attempts:
                time.sleep(backoff)
                backoff *= 2
                continue
            raise RuntimeError(f"Connection error after {attempt} attempts: {e}") from e

    raise RuntimeError(f"Request failed: {last_err}")


def make_error_response(req_id: Any, code: int, message: str) -> dict[str, Any]:
    return {
        "jsonrpc": "2.0",
        "id": req_id,
        "error": {
            "code": code,
            "message": message,
        },
    }


def write_message(msg: dict[str, Any]) -> None:
    sys.stdout.write(json.dumps(msg, separators=(",", ":")) + "\n")
    sys.stdout.flush()


def main() -> int:
    # Ensure binary/UTF-8 clean stdio on Windows
    if hasattr(sys.stdin, "reconfigure"):
        sys.stdin.reconfigure(encoding="utf-8", errors="replace")
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")

    url = get_env("BINOME_MCP_URL", DEFAULT_URL)
    token = get_env("BINOME_API_TOKEN", "")
    insecure_raw = get_env("BINOME_TLS_INSECURE", "1")
    insecure = insecure_raw.lower() not in {"0", "false", "no"}
    timeout_s = float(get_env("BINOME_TIMEOUT", "120"))
    ssl_ctx = build_ssl_context(insecure)
    session_id: Optional[str] = None

    for raw_line in sys.stdin:
        line = raw_line.strip()
        if not line:
            continue

        try:
            msg: dict[str, Any] = json.loads(line)
        except json.JSONDecodeError as e:
            write_message(make_error_response(None, -32700, f"Invalid JSON from client: {e}"))
            continue

        has_id = "id" in msg and msg["id"] is not None
        req_id = msg.get("id")
        method = msg.get("method", "")

        # Only retry idempotent discovery/init calls automatically
        allow_retry = method in IDEMPOTENT_METHODS

        try:
            resp, session_id = post_jsonrpc(
                url=url,
                token=token,
                payload_bytes=line.encode("utf-8"),
                ssl_ctx=ssl_ctx,
                session_id=session_id,
                timeout_s=timeout_s,
                allow_retry=allow_retry,
            )
            if has_id:
                if resp is not None:
                    write_message(resp)
                else:
                    write_message(make_error_response(req_id, -32603, "Empty response from upstream MCP server"))
        except Exception as exc:
            if has_id:
                write_message(make_error_response(req_id, -32603, str(exc)))

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
