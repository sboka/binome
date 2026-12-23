#!/usr/bin/env python3
"""Unit and loopback HTTP tests for binome_mcp_passthrough.py."""

from __future__ import annotations

import http.server
import json
import os
import subprocess
import sys
import threading
import unittest
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPT_DIR))
import binome_mcp_passthrough as passthrough  # noqa: E402


class TestHelpers(unittest.TestCase):
    def test_extract_json_from_sse(self) -> None:
        sse_body = (
            "event: message\n"
            'data: {"jsonrpc":"2.0","id":1,"result":{"step":1}}\n\n'
            "event: message\n"
            'data: {"jsonrpc":"2.0","id":1,"result":{"step":2}}\n\n'
        )
        extracted = passthrough.extract_json_from_sse(sse_body)
        self.assertIsNotNone(extracted)
        self.assertEqual(json.loads(extracted)["result"]["step"], 2)

    def test_get_env_default_and_override(self) -> None:
        old_b = os.environ.get("BINOME_MCP_URL")
        try:
            os.environ.pop("BINOME_MCP_URL", None)
            self.assertEqual(
                passthrough.get_env("BINOME_MCP_URL", "http://fallback"),
                "http://fallback",
            )
            os.environ["BINOME_MCP_URL"] = "  https://binome.example/mcp  "
            self.assertEqual(
                passthrough.get_env("BINOME_MCP_URL", "http://fallback"),
                "https://binome.example/mcp",
            )
        finally:
            if old_b is None:
                os.environ.pop("BINOME_MCP_URL", None)
            else:
                os.environ["BINOME_MCP_URL"] = old_b


class TestStdioPassthroughIntegration(unittest.TestCase):
    def setUp(self) -> None:
        self.calls: list[dict[str, object]] = []
        self.fail_first_list = True
        parent = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, format: str, *args: object) -> None:  # noqa: A002
                pass

            def do_POST(self) -> None:  # noqa: N802
                length = int(self.headers.get("Content-Length", "0"))
                raw = self.rfile.read(length).decode("utf-8")
                req = json.loads(raw)
                parent.calls.append(
                    {
                        "auth": self.headers.get("Authorization"),
                        "sid": self.headers.get("Mcp-Session-Id"),
                        "method": req.get("method"),
                    }
                )
                method = req.get("method")
                if method == "initialize":
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Mcp-Session-Id", "sess-123")
                    self.end_headers()
                    self.wfile.write(
                        json.dumps({"jsonrpc": "2.0", "id": req["id"], "result": {"ok": True}}).encode()
                    )
                    return
                if method == "tools/list":
                    if parent.fail_first_list:
                        parent.fail_first_list = False
                        self.send_response(503)
                        self.end_headers()
                        self.wfile.write(b"transient unavailable")
                        return
                    self.send_response(200)
                    self.send_header("Content-Type", "text/event-stream")
                    self.end_headers()
                    payload = json.dumps({"jsonrpc": "2.0", "id": req["id"], "result": {"tools": []}})
                    self.wfile.write(f"event: message\ndata: {payload}\n\n".encode())
                    return
                if method == "tools/call":
                    self.send_response(503)
                    self.end_headers()
                    self.wfile.write(b"upstream busy")
                    return
                self.send_response(202)
                self.end_headers()

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def tearDown(self) -> None:
        self.server.shutdown()
        self.server.server_close()

    def test_stdio_roundtrip_retry_and_error(self) -> None:
        script = str(SCRIPT_DIR / "binome_mcp_passthrough.py")
        env = os.environ.copy()
        env["BINOME_MCP_URL"] = f"http://127.0.0.1:{self.port}/mcp"
        env["BINOME_API_TOKEN"] = "test-bearer-token"
        env["BINOME_TLS_INSECURE"] = "0"

        stdin_lines = "\n".join(
            [
                json.dumps({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {}}),
                json.dumps({"jsonrpc": "2.0", "method": "notifications/initialized"}),
                json.dumps({"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}}),
                json.dumps({"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": {"name": "ssh_exec"}}),
                "not-json",
            ]
        ) + "\n"

        proc = subprocess.run(
            [sys.executable, script],
            input=stdin_lines,
            text=True,
            capture_output=True,
            env=env,
            timeout=15,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out_msgs = [json.loads(line) for line in proc.stdout.strip().splitlines()]
        # 4 responses: id 1 (init), id 2 (tools/list after retry + SSE unwrap), id 3 (error, no retry), parse error
        self.assertEqual(len(out_msgs), 4)
        self.assertEqual(out_msgs[0]["result"], {"ok": True})
        self.assertEqual(out_msgs[1]["result"], {"tools": []})
        self.assertIn("HTTP 503", out_msgs[2]["error"]["message"])
        self.assertEqual(out_msgs[3]["error"]["code"], -32700)

        # Confirm auth header & session ID propagation and that tools/call was NOT retried
        self.assertEqual(self.calls[0]["auth"], "Bearer test-bearer-token")
        self.assertEqual(self.calls[1]["sid"], "sess-123")
        tool_call_attempts = [c for c in self.calls if c["method"] == "tools/call"]
        self.assertEqual(len(tool_call_attempts), 1)


if __name__ == "__main__":
    unittest.main()
