// L5 live E2E test & throughput benchmark for Pure-Gateway Zero-Disk MCP File Transfers (Issue #30 Option A)
// Usage: node scripts/e2e/l5-transfer.mjs [base-url]
// Expects running containers on e2e-net: binome-e2e (zero staging volume!), binome-e2e-target, binome-e2e-target-b.
import assert from "node:assert/strict";
import crypto from "node:crypto";
import http from "node:http";
import { execFileSync, spawnSync } from "node:child_process";

const base = process.argv[2] || "http://127.0.0.1:8081";
const authUser = process.env.E2E_AUTH_USER || "e2eadmin";
const authPass = process.env.E2E_AUTH_PASS || "e2e-test-pass";
const basicHeader = "Basic " + Buffer.from(`${authUser}:${authPass}`).toString("base64");
const appContainer = process.env.E2E_APP_CONTAINER || "binome-e2e";
const targetA = process.env.E2E_TARGET_A || "binome-e2e-target";
const targetB = process.env.E2E_TARGET_B || "binome-e2e-target-b";
const aliasA = "Target Alpha";
const aliasB = "Target Beta";

const transactions = [];

function recordTx({ name, transport, direction, mode, bytes, durationMs, verified }) {
  const sec = Math.max(durationMs / 1000, 0.001);
  const mbps = (bytes / 1e6) / sec;
  const mibps = (bytes / (1024 * 1024)) / sec;
  transactions.push({
    name,
    transport,
    direction,
    mode,
    bytes,
    duration_ms: Math.round(durationMs),
    mb_per_sec: Number(mbps.toFixed(2)),
    mib_per_sec: Number(mibps.toFixed(2)),
    sha256_verified: Boolean(verified),
  });
}

function dockerExec(container, cmd) {
  const res = spawnSync("docker", ["exec", container, "sh", "-c", cmd], {
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
  });
  if (res.status !== 0) {
    throw new Error(`docker exec ${container} failed (${res.status}): ${res.stderr || res.stdout}`);
  }
  return res.stdout.trim();
}

function remoteSha256(container, remotePath) {
  return dockerExec(container, `sha256sum '${remotePath}' | awk '{print $1}'`).trim();
}

async function mcpCall(method, params, token) {
  const id = Math.floor(Math.random() * 1e9);
  const t0 = performance.now();
  const r = await fetch(`${base}/mcp`, {
    method: "POST",
    headers: { "content-type": "application/json", authorization: `Bearer ${token}` },
    body: JSON.stringify({ jsonrpc: "2.0", id, method, params }),
  });
  const j = await r.json();
  return { status: r.status, json: j, wallMs: performance.now() - t0 };
}

async function callTool(name, args, token) {
  const { status, json, wallMs } = await mcpCall("tools/call", { name, arguments: args }, token);
  assert.equal(status, 200, `${name} expected HTTP 200, got ${status}`);
  assert.ok(!json.error, `${name} JSON-RPC error: ${JSON.stringify(json.error)}`);
  const text = json.result?.content?.[0]?.text || "";
  const isError = Boolean(json.result?.isError);
  let parsed = null;
  if (!isError) {
    try { parsed = JSON.parse(text); } catch { /* plain text */ }
  }
  return { isError, text, parsed, wallMs };
}

async function pollTaskUntilDone(taskID, token, timeoutMs = 90000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const res = await callTool("ssh_get_task", { task_id: taskID }, token);
    assert.equal(res.isError, false, `ssh_get_task failed: ${res.text}`);
    if (res.parsed.status !== "running") {
      return res.parsed;
    }
    await new Promise((r) => setTimeout(r, 80));
  }
  throw new Error(`Timed out waiting for async task ${taskID}`);
}

async function createToken(name, permissions) {
  const r = await fetch(`${base}/api/tokens`, {
    method: "POST",
    headers: { "content-type": "application/json", authorization: basicHeader },
    body: JSON.stringify({ name, permissions }),
  });
  assert.equal(r.status, 201, `createToken ${name} expected 201, got ${r.status}`);
  const j = await r.json();
  return j.raw_token;
}

// Local HTTP fixture server for source_url & mid-flight cancel tests.
const urlPayload10MiB = crypto.randomBytes(10 * 1024 * 1024);
const urlPayload10MiBHash = crypto.createHash("sha256").update(urlPayload10MiB).digest("hex");
let slowStartedResolve;
const slowStartedPromise = new Promise((r) => { slowStartedResolve = r; });

const fixtureServer = http.createServer((req, res) => {
  if (req.url === "/payload-10m.bin") {
    res.writeHead(200, {
      "Content-Type": "application/octet-stream",
      "Content-Length": String(urlPayload10MiB.length),
    });
    res.end(urlPayload10MiB);
    return;
  }
  if (req.url === "/slow.bin") {
    res.writeHead(200, { "Content-Type": "application/octet-stream" });
    res.write(Buffer.alloc(64 * 1024, 0x5a));
    slowStartedResolve();
    const timer = setInterval(() => {
      if (!res.writableEnded) res.write(Buffer.alloc(16 * 1024, 0x5a));
    }, 500);
    req.on("close", () => clearInterval(timer));
    return;
  }
  res.writeHead(404);
  res.end("not found");
});

await new Promise((resolve) => fixtureServer.listen(0, "0.0.0.0", resolve));
const fixturePort = fixtureServer.address().port;
const fixtureBase = `http://host.docker.internal:${fixturePort}`;
console.log(`Fixture HTTP server listening on 0.0.0.0:${fixturePort} (container URL: ${fixtureBase})`);

try {
  // T1: Health, tokens, 24-tool discovery, onboard Target Alpha & Target Beta
  const health = await fetch(`${base}/api/health`);
  assert.equal(health.status, 200, "health check failed");
  const adminToken = await createToken("e2e-optA-admin", ["admin"]);
  const roToken = await createToken("e2e-optA-ro", ["sftp:read", "mcp:read"]);
  const writeOnlyToken = await createToken("e2e-optA-wo", ["sftp:write"]);

  const lt = await mcpCall("tools/list", {}, adminToken);
  const tools = lt.json.result?.tools || [];
  assert.equal(tools.length, 24, `expected 24 MCP tools, got ${tools.length}`);
  const toolNames = new Set(tools.map((t) => t.name));
  for (const reqTool of [
    "ssh_upload_file",
    "ssh_upload_file_async",
    "ssh_download_file",
    "ssh_transfer_file",
    "ssh_transfer_file_async",
  ]) {
    assert.ok(toolNames.has(reqTool), `missing tool ${reqTool}`);
  }
  assert.ok(!toolNames.has("ssh_download_file_async"), "Option A should not expose ssh_download_file_async");

  for (const [alias, host] of [[aliasA, targetA], [aliasB, targetB]]) {
    const ob = await callTool("ssh_onboard_host", {
      name: alias,
      host,
      port: 2222,
      username: "pwuser",
      password: "e2epw",
      folder: "E2E",
    }, adminToken);
    assert.equal(ob.isError, false, `onboard ${alias} failed: ${ob.text}`);
  }
  dockerExec(targetA, `rm -rf /sftpbox/e2e_optA`);
  dockerExec(targetB, `rm -rf /sftpbox/e2e_optA`);
  console.log("PASS T1: 24 MCP tools discovered, Target Alpha & Target Beta onboarded");

  // T2: Stateless HTTP raw upload 25 MiB -> Target Alpha (create_dirs + mode 0755)
  const buf25m = crypto.randomBytes(25 * 1024 * 1024);
  const hash25m = crypto.createHash("sha256").update(buf25m).digest("hex");
  const alpha25m = "/sftpbox/e2e_optA/nested/blob_25m.bin";
  {
    const upUrl = `${base}/api/ssh/sftp/upload?host_or_id=${encodeURIComponent(aliasA)}&remote_path=${encodeURIComponent(alpha25m)}&mode=0755`;
    const t0 = performance.now();
    const r = await fetch(upUrl, {
      method: "POST",
      headers: { authorization: `Bearer ${adminToken}`, "content-type": "application/octet-stream" },
      body: buf25m,
    });
    const wallMs = performance.now() - t0;
    assert.equal(r.status, 200, `T2 upload failed: ${r.status}`);
    const j = await r.json();
    assert.equal(j.sha256, hash25m);
    assert.equal(remoteSha256(targetA, alpha25m), hash25m);
    assert.equal(dockerExec(targetA, `stat -c %a '${alpha25m}'`), "755");
    recordTx({
      name: "POST /api/ssh/sftp/upload (25 MiB raw)",
      transport: "rest-http",
      direction: "upload",
      mode: "http-raw-stream",
      bytes: j.bytes_transferred,
      durationMs: Math.max(wallMs, 1),
      verified: true,
    });
    console.log(`PASS T2: HTTP raw upload 25 MiB + chmod 0755 (${Math.round(wallMs)} ms)`);
  }

  // T3: Stateless HTTP raw upload 50 MiB -> Target Alpha
  const buf50m = crypto.randomBytes(50 * 1024 * 1024);
  const hash50m = crypto.createHash("sha256").update(buf50m).digest("hex");
  const alpha50m = "/sftpbox/e2e_optA/blob_50m.bin";
  {
    const upUrl = `${base}/api/ssh/sftp/upload?host_or_id=${encodeURIComponent(aliasA)}&remote_path=${encodeURIComponent(alpha50m)}`;
    const t0 = performance.now();
    const r = await fetch(upUrl, {
      method: "POST",
      headers: { authorization: `Bearer ${adminToken}`, "content-type": "application/octet-stream" },
      body: buf50m,
    });
    const wallMs = performance.now() - t0;
    assert.equal(r.status, 200, `T3 upload failed: ${r.status}`);
    const j = await r.json();
    assert.equal(j.sha256, hash50m);
    assert.equal(remoteSha256(targetA, alpha50m), hash50m);
    recordTx({
      name: "POST /api/ssh/sftp/upload (50 MiB raw)",
      transport: "rest-http",
      direction: "upload",
      mode: "http-raw-stream",
      bytes: j.bytes_transferred,
      durationMs: Math.max(wallMs, 1),
      verified: true,
    });
    console.log(`PASS T3: HTTP raw upload 50 MiB (${Math.round(wallMs)} ms)`);
  }

  // T4: Stateless HTTP streaming download 50 MiB from Target Alpha + X-Transfer-SHA256 trailer
  {
    const dlResult = await new Promise((resolve, reject) => {
      const t0 = performance.now();
      const hasher = crypto.createHash("sha256");
      let total = 0;
      const req = http.request(`${base}/api/ssh/sftp/download?host_or_id=${encodeURIComponent(aliasA)}&remote_path=${encodeURIComponent(alpha50m)}`, {
        method: "GET",
        headers: { authorization: `Bearer ${adminToken}` },
      }, (res) => {
        res.on("data", (chunk) => {
          total += chunk.length;
          hasher.update(chunk);
        });
        res.on("end", () => {
          resolve({
            status: res.statusCode,
            bytes: total,
            sha256: hasher.digest("hex"),
            trailerSha: res.trailers["x-transfer-sha256"],
            wallMs: performance.now() - t0,
          });
        });
      });
      req.on("error", reject);
      req.end();
    });
    assert.equal(dlResult.status, 200);
    assert.equal(dlResult.bytes, buf50m.length);
    assert.equal(dlResult.sha256, hash50m);
    assert.equal(dlResult.trailerSha, hash50m);
    recordTx({
      name: "GET /api/ssh/sftp/download (50 MiB stream)",
      transport: "rest-http",
      direction: "download",
      mode: "http-stream+trailer",
      bytes: dlResult.bytes,
      durationMs: Math.max(dlResult.wallMs, 1),
      verified: true,
    });
    console.log(`PASS T4: HTTP stream download 50 MiB + X-Transfer-SHA256 trailer (${Math.round(dlResult.wallMs)} ms)`);
  }

  // T5: Overwrite 409 guard + O(1) instant .bak backup on existing 25 MiB remote file
  {
    const dup = await fetch(`${base}/api/ssh/sftp/upload?host_or_id=${encodeURIComponent(aliasA)}&remote_path=${encodeURIComponent(alpha25m)}`, {
      method: "POST",
      headers: { authorization: `Bearer ${adminToken}`, "content-type": "application/octet-stream" },
      body: Buffer.from("dup"),
    });
    assert.equal(dup.status, 409);

    const smallV2 = crypto.randomBytes(64 * 1024);
    const smallV2Hash = crypto.createHash("sha256").update(smallV2).digest("hex");
    const form = new FormData();
    form.append("host_or_id", aliasA);
    form.append("remote_path", alpha25m);
    form.append("overwrite", "true");
    form.append("backup", "true");
    form.append("file", new Blob([smallV2]), "blob_25m.bin");

    const t0 = performance.now();
    const r = await fetch(`${base}/api/ssh/sftp/upload`, {
      method: "POST",
      headers: { authorization: `Bearer ${adminToken}` },
      body: form,
    });
    const ovMs = performance.now() - t0;
    assert.equal(r.status, 200);
    const j = await r.json();
    assert.equal(j.sha256, smallV2Hash);
    assert.equal(j.backup_path, `${alpha25m}.bak`);
    assert.equal(remoteSha256(targetA, `${alpha25m}.bak`), hash25m);
    console.log(`PASS T5: 409 guard + O(1) .bak rename of existing 25 MiB file completed in ${Math.round(ovMs)} ms`);
  }

  // T6: ssh_upload_file (content_base64 2 MiB) & ssh_download_file (2 MiB inline base64)
  const alpha2m = "/sftpbox/e2e_optA/inline_2m.bin";
  const buf2m = crypto.randomBytes(2 * 1024 * 1024);
  const hash2m = crypto.createHash("sha256").update(buf2m).digest("hex");
  {
    const up = await callTool("ssh_upload_file", {
      host_or_id: aliasA,
      content_base64: buf2m.toString("base64"),
      remote_path: alpha2m,
    }, adminToken);
    assert.equal(up.isError, false, `T6 upload failed: ${up.text}`);
    assert.equal(up.parsed.sha256, hash2m);
    recordTx({
      name: "ssh_upload_file (2 MiB content_base64)",
      transport: "mcp-http",
      direction: "upload",
      mode: "content_base64",
      bytes: up.parsed.bytes_transferred,
      durationMs: Math.max(up.parsed.duration_ms, 1),
      verified: true,
    });

    const dl = await callTool("ssh_download_file", {
      host_or_id: aliasA,
      remote_path: alpha2m,
    }, adminToken);
    assert.equal(dl.isError, false, `T6 download failed: ${dl.text}`);
    const decoded = Buffer.from(dl.parsed.content_base64, "base64");
    assert.equal(crypto.createHash("sha256").update(decoded).digest("hex"), hash2m);
    assert.equal(dl.parsed.sha256, hash2m);
    recordTx({
      name: "ssh_download_file (2 MiB inline base64)",
      transport: "mcp-http",
      direction: "download",
      mode: "base64",
      bytes: dl.parsed.bytes_transferred,
      durationMs: Math.max(dl.parsed.duration_ms, 1),
      verified: true,
    });
    console.log(`PASS T6: base64 upload (${up.parsed.duration_ms} ms) & download (${dl.parsed.duration_ms} ms) 2 MiB`);
  }

  // T7: ssh_upload_file via source_url (10 MiB HTTP -> SFTP zero-disk stream) + 404 check
  {
    const remotePath = "/sftpbox/e2e_optA/url_10m.bin";
    const r = await callTool("ssh_upload_file", {
      host_or_id: aliasA,
      source_url: `${fixtureBase}/payload-10m.bin`,
      remote_path: remotePath,
    }, adminToken);
    assert.equal(r.isError, false, `T7 failed: ${r.text}`);
    assert.equal(r.parsed.sha256, urlPayload10MiBHash);
    assert.equal(remoteSha256(targetA, remotePath), urlPayload10MiBHash);
    recordTx({
      name: "ssh_upload_file (10 MiB source_url)",
      transport: "mcp-http",
      direction: "upload",
      mode: "source_url",
      bytes: r.parsed.bytes_transferred,
      durationMs: Math.max(r.parsed.duration_ms, 1),
      verified: true,
    });

    const miss = await callTool("ssh_upload_file", {
      host_or_id: aliasA,
      source_url: `${fixtureBase}/missing`,
      remote_path: "/sftpbox/e2e_optA/never.bin",
    }, adminToken);
    assert.equal(miss.isError, true);
    assert.match(miss.text, /HTTP 404/);
    console.log(`PASS T7: source_url 10 MiB (${r.parsed.duration_ms} ms) + 404 check`);
  }

  // T8: Sync Host-to-Host SFTP stream (25 MiB Alpha -> Beta, 0 B disk on Binôme)
  const beta25m = "/sftpbox/e2e_optA/h2h/from_alpha_25m.bin";
  {
    const r = await callTool("ssh_transfer_file", {
      src_host: aliasA,
      src_path: `${alpha25m}.bak`, // original 25 MiB file
      dst_host: aliasB,
      dst_path: beta25m,
      create_dirs: true,
      mode: "0644",
    }, adminToken);
    assert.equal(r.isError, false, `T8 failed: ${r.text}`);
    assert.equal(r.parsed.sha256, hash25m);
    assert.equal(r.parsed.bytes_transferred, buf25m.length);
    assert.equal(remoteSha256(targetB, beta25m), hash25m);
    assert.equal(dockerExec(targetB, `stat -c %a '${beta25m}'`), "644");
    recordTx({
      name: "ssh_transfer_file (25 MiB Alpha -> Beta)",
      transport: "mcp-http",
      direction: "host-to-host",
      mode: "sftp-pipe-sync",
      bytes: r.parsed.bytes_transferred,
      durationMs: Math.max(r.parsed.duration_ms, 1),
      verified: true,
    });
    console.log(`PASS T8: Sync host-to-host 25 MiB Alpha -> Beta (${r.parsed.duration_ms} ms)`);
  }

  // T9: Async Host-to-Host SFTP stream (50 MiB Alpha -> Beta, 0 B disk on Binôme)
  const beta50m = "/sftpbox/e2e_optA/h2h/from_alpha_50m.bin";
  {
    const launch = await callTool("ssh_transfer_file_async", {
      src_host: aliasA,
      src_path: alpha50m,
      dst_host: aliasB,
      dst_path: beta50m,
    }, adminToken);
    assert.equal(launch.isError, false, `T9 launch failed: ${launch.text}`);
    assert.equal(launch.parsed.kind, "transfer");

    const done = await pollTaskUntilDone(launch.parsed.task_id, adminToken);
    assert.equal(done.status, "completed", `T9 did not complete: ${JSON.stringify(done)}`);
    assert.equal(done.sha256, hash50m);
    assert.equal(done.bytes_transferred, buf50m.length);
    assert.equal(remoteSha256(targetB, beta50m), hash50m);
    recordTx({
      name: "ssh_transfer_file_async (50 MiB Alpha -> Beta)",
      transport: "mcp-http",
      direction: "host-to-host",
      mode: "sftp-pipe-async",
      bytes: done.bytes_transferred,
      durationMs: Math.max(done.duration_ms, 1),
      verified: true,
    });

    const list = await callTool("ssh_list_tasks", { limit: 10 }, adminToken);
    assert.equal(list.isError, false);
    assert.ok(list.parsed.some((t) => t.id === launch.parsed.task_id && t.kind === "transfer"));
    console.log(`PASS T9: Async host-to-host 50 MiB Alpha -> Beta (${done.duration_ms} ms)`);
  }

  // T10: Host-to-Host overwrite guard + instant O(1) .bak rename on Target Beta (25 MiB)
  {
    const dup = await callTool("ssh_transfer_file", {
      src_host: aliasA,
      src_path: alpha2m,
      dst_host: aliasB,
      dst_path: beta25m,
    }, adminToken);
    assert.equal(dup.isError, true);
    assert.match(dup.text, /already exists/i);

    const ov = await callTool("ssh_transfer_file", {
      src_host: aliasA,
      src_path: alpha2m,
      dst_host: aliasB,
      dst_path: beta25m,
      overwrite: true,
      backup: true,
    }, adminToken);
    assert.equal(ov.isError, false, `T10 overwrite failed: ${ov.text}`);
    assert.equal(ov.parsed.backup_path, `${beta25m}.bak`);
    assert.equal(remoteSha256(targetB, beta25m), hash2m);
    assert.equal(remoteSha256(targetB, `${beta25m}.bak`), hash25m);
    console.log(`PASS T10: Host-to-host overwrite=false rejected; O(1) .bak rename of 25 MiB completed (${ov.parsed.duration_ms} ms)`);
  }

  // T11: Stateless REST Host-to-Host (POST /api/ssh/sftp/transfer 25 MiB Beta -> Alpha)
  {
    const alphaReturn = "/sftpbox/e2e_optA/returned_from_beta_25m.bin";
    const t0 = performance.now();
    const r = await fetch(`${base}/api/ssh/sftp/transfer`, {
      method: "POST",
      headers: { authorization: `Bearer ${adminToken}`, "content-type": "application/json" },
      body: JSON.stringify({
        src_host: aliasB,
        src_path: `${beta25m}.bak`,
        dst_host: aliasA,
        dst_path: alphaReturn,
      }),
    });
    const wallMs = performance.now() - t0;
    assert.equal(r.status, 200, `T11 REST transfer failed: ${r.status}`);
    const j = await r.json();
    assert.equal(j.sha256, hash25m);
    assert.equal(remoteSha256(targetA, alphaReturn), hash25m);
    recordTx({
      name: "POST /api/ssh/sftp/transfer (25 MiB Beta -> Alpha)",
      transport: "rest-http",
      direction: "host-to-host",
      mode: "rest-sftp-pipe",
      bytes: j.bytes_transferred,
      durationMs: Math.max(wallMs, 1),
      verified: true,
    });
    console.log(`PASS T11: REST host-to-host 25 MiB Beta -> Alpha (${Math.round(wallMs)} ms)`);
  }

  // T12: Async upload cancel mid-flight (zero leftover remote temp file)
  {
    const remotePath = "/sftpbox/e2e_optA/cancelled_slow.bin";
    const launch = await callTool("ssh_upload_file_async", {
      host_or_id: aliasA,
      source_url: `${fixtureBase}/slow.bin`,
      remote_path: remotePath,
    }, adminToken);
    assert.equal(launch.isError, false, `T12 launch failed: ${launch.text}`);
    await slowStartedPromise;
    await new Promise((r) => setTimeout(r, 150));

    const cancel = await callTool("ssh_cancel_task", { task_id: launch.parsed.task_id }, adminToken);
    assert.equal(cancel.isError, false, `T12 cancel failed: ${cancel.text}`);
    assert.equal(cancel.parsed.cancelled, true);
    assert.equal(cancel.parsed.status, "cancelled");
    await new Promise((r) => setTimeout(r, 250));
    const leftover = dockerExec(targetA, `ls -la /sftpbox/e2e_optA | grep -E 'cancelled_slow|binome-tmp' || true`);
    assert.equal(leftover, "", `expected zero leftover temp files, got: ${leftover}`);
    console.log("PASS T12: async upload cancelled mid-flight with zero leftover temp files");
  }

  // T13: Token scope enforcement (sftp:read vs sftp:write-only)
  {
    const roUp = await callTool("ssh_upload_file", {
      host_or_id: aliasA,
      content_base64: Buffer.from("nope").toString("base64"),
      remote_path: "/sftpbox/e2e_optA/ro_denied.bin",
    }, roToken);
    assert.equal(roUp.isError, true);
    assert.match(roUp.text, /permission denied/i);

    const roTx = await callTool("ssh_transfer_file", {
      src_host: aliasA,
      src_path: alpha2m,
      dst_host: aliasB,
      dst_path: "/sftpbox/e2e_optA/ro_denied_tx.bin",
    }, roToken);
    assert.equal(roTx.isError, true);
    assert.match(roTx.text, /permission denied/i);

    const woTx = await callTool("ssh_transfer_file", {
      src_host: aliasA,
      src_path: alpha2m,
      dst_host: aliasB,
      dst_path: "/sftpbox/e2e_optA/wo_denied_tx.bin",
    }, writeOnlyToken);
    assert.equal(woTx.isError, true);
    assert.match(woTx.text, /permission denied/i);

    const roDl = await callTool("ssh_download_file", {
      host_or_id: aliasA,
      remote_path: "/sftpbox/alpha.txt",
    }, roToken);
    assert.equal(roDl.isError, false, `RO download should succeed: ${roDl.text}`);
    console.log("PASS T13: token scopes enforced (sftp:read & sftp:write-only checks)");
  }

  // T14: SSE transport (/mcp/sse -> /mcp/message) 24 tools + live 2 MiB host-to-host transfer
  {
    const controller = new AbortController();
    const sse = await fetch(`${base}/mcp/sse?token=${encodeURIComponent(adminToken)}`, { signal: controller.signal });
    assert.equal(sse.status, 200);
    const reader = sse.body.getReader();
    let buf = "";
    let msgPath = null;
    const sseEvents = [];
    const pump = (async () => {
      try {
        while (true) {
          const { value, done } = await reader.read();
          if (done) break;
          buf += new TextDecoder().decode(value);
          let idx;
          while ((idx = buf.indexOf("\n\n")) >= 0) {
            const chunk = buf.slice(0, idx);
            buf = buf.slice(idx + 2);
            for (const line of chunk.split("\n")) {
              if (line.startsWith("data:")) {
                const p = line.slice(5).trim();
                try { sseEvents.push(JSON.parse(p)); }
                catch { if (p.startsWith("/")) msgPath = p; }
              }
            }
          }
        }
      } catch { /* aborted */ }
    })();

    for (let i = 0; i < 50 && !msgPath; i++) await new Promise((r) => setTimeout(r, 50));
    assert.ok(msgPath, "missing SSE endpoint event");

    async function sseRpc(id, method, params) {
      const r = await fetch(`${base}${msgPath}`, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ jsonrpc: "2.0", id, method, params }),
      });
      assert.equal(r.status, 200);
      for (let i = 0; i < 100; i++) {
        const hitIdx = sseEvents.findIndex((e) => e && e.id === id);
        if (hitIdx >= 0) return sseEvents.splice(hitIdx, 1)[0];
        await new Promise((r) => setTimeout(r, 50));
      }
      throw new Error(`SSE response timeout for id ${id}`);
    }

    const sseList = await sseRpc(1, "tools/list", {});
    assert.equal(sseList.result.tools.length, 24);

    const sseTx = await sseRpc(2, "tools/call", {
      name: "ssh_transfer_file",
      arguments: {
        src_host: aliasA,
        src_path: alpha2m,
        dst_host: aliasB,
        dst_path: "/sftpbox/e2e_optA/sse_h2h_2m.bin",
      },
    });
    const sseParsed = JSON.parse(sseTx.result.content[0].text);
    assert.equal(sseParsed.sha256, hash2m);
    recordTx({
      name: "ssh_transfer_file (2 MiB via SSE)",
      transport: "mcp-sse",
      direction: "host-to-host",
      mode: "sftp-pipe-sync",
      bytes: sseParsed.bytes_transferred,
      durationMs: Math.max(sseParsed.duration_ms, 1),
      verified: true,
    });
    controller.abort();
    await pump;
    console.log(`PASS T14: SSE transport 24 tools + live 2 MiB host-to-host (${sseParsed.duration_ms} ms)`);
  }

  // T15: Stdio transport (binome mcp --db /data/binome.db) 24 tools + live ssh_download_file
  {
    const lines = [
      JSON.stringify({ jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2024-11-05" } }),
      JSON.stringify({ jsonrpc: "2.0", id: 2, method: "tools/list", params: {} }),
      JSON.stringify({
        jsonrpc: "2.0",
        id: 3,
        method: "tools/call",
        params: {
          name: "ssh_download_file",
          arguments: { host_or_id: aliasA, remote_path: alpha2m },
        },
      }),
    ].join("\n") + "\n";

    const stdioOut = execFileSync("docker", [
      "exec", "-i", appContainer,
      "/app/binome", "mcp", "--db", "/data/binome.db",
    ], { input: lines, encoding: "utf8", maxBuffer: 16 * 1024 * 1024 });

    const replies = stdioOut.trim().split("\n").map((l) => JSON.parse(l));
    assert.equal(replies.length, 3);
    assert.equal(replies[1].result.tools.length, 24);
    const dlParsed = JSON.parse(replies[2].result.content[0].text);
    assert.equal(dlParsed.sha256, hash2m);
    recordTx({
      name: "ssh_download_file (2 MiB via stdio)",
      transport: "mcp-stdio",
      direction: "download",
      mode: "base64",
      bytes: dlParsed.bytes_transferred,
      durationMs: Math.max(dlParsed.duration_ms, 1),
      verified: true,
    });
    console.log(`PASS T15: stdio transport 24 tools + live 2 MiB download (${dlParsed.duration_ms} ms)`);
  }

  // T16: Audit trail verification
  {
    const au = await fetch(`${base}/api/mcp/audit?limit=200`, { headers: { authorization: `Bearer ${adminToken}` } });
    assert.equal(au.status, 200);
    const rows = await au.json();
    const seen = new Set(rows.map((r) => r.tool_name));
    for (const tool of ["ssh_upload_file", "ssh_download_file", "ssh_transfer_file", "ssh_transfer_file_async", "ssh_upload_file_async"]) {
      assert.ok(seen.has(tool), `audit trail missing ${tool}`);
    }
    const blockedCount = rows.filter((r) => r.status === "blocked").length;
    assert.ok(blockedCount >= 3, `expected >= 3 blocked audit rows, got ${blockedCount}`);
    const byteTxRows = rows.filter((r) => r.tool_name === "ssh_transfer_file" && r.status === "ok" && r.bytes > 0);
    assert.ok(byteTxRows.length >= 4, `expected >= 4 host-to-host transfer audit rows with bytes > 0, got ${byteTxRows.length}`);
    console.log(`PASS T16: audit trail verified (${rows.length} rows, ${blockedCount} blocked, ${byteTxRows.length} host-to-host rows with bytes > 0)`);
  }

  console.log("\n=== OPTION A (PIPELINED + O(1) BACKUP + HOST-TO-HOST) THROUGHPUT SUMMARY ===");
  console.table(transactions);
  console.log("THROUGHPUT_JSON=" + JSON.stringify(transactions));
} finally {
  fixtureServer.closeAllConnections?.();
  fixtureServer.close();
}
