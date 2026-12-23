// L5 live MCP runner: node scripts/e2e/l5-run.mjs <base-url>
// Reads raw tokens from l5_tokens.json in the repo root (run from repo root).
import fs from "node:fs";
import path from "node:path";

const base = (process.argv[2] || "http://127.0.0.1:8081");
const toks = fs.readFileSync(path.join(process.cwd(), "l5_tokens.json")).toString().split("\n")
  .filter(Boolean).map(l => JSON.parse(l).raw_token);
let [adminT, roT] = toks;

async function call(label, method, params, token) {
  const id = Math.floor(Math.random() * 1e9);
  const r = await fetch(`${base}/mcp`, {
    method: "POST",
    headers: { "content-type": "application/json", authorization: `Bearer ${token}` },
    body: JSON.stringify({ jsonrpc: "2.0", id, method, params }),
  });
  const j = await r.json();
  console.log(`${label} [HTTP ${r.status}] ->`, JSON.stringify(j.result ?? j.error ?? j).slice(0, 300));
  return j;
}

const T = "Live Password";
await call("initialize", "initialize", { protocolVersion: "2024-11-05", clientInfo: { name: "l5-e2e" } }, adminT);
const lt = await call("tools/list", "tools/list", {}, adminT);
console.log(`tools/list -> ${lt.result?.tools?.length ?? "??"} tools`);

await call("ssh_list_hosts", "tools/call", { name: "ssh_list_hosts", arguments: {} }, adminT);
await call("ssh_get_host_info", "tools/call", { name: "ssh_get_host_info", arguments: { host_or_id: T } }, adminT);
await call("ssh_exec uname", "tools/call", { name: "ssh_exec", arguments: { host_or_id: T, command: "uname -a" } }, adminT);
await call("ssh_read_file alpha", "tools/call", { name: "ssh_read_file", arguments: { host_or_id: T, path: "/sftpbox/alpha.txt" } }, adminT);
await call("ssh_write_file l5.txt", "tools/call", { name: "ssh_write_file", arguments: { host_or_id: T, path: "/sftpbox/l5.txt", content: "l5-mcp-write" } }, adminT);
await call("ssh_list_dir sftpbox", "tools/call", { name: "ssh_list_dir", arguments: { host_or_id: T, path: "/sftpbox" } }, adminT);
await call("ssh_file_action rename", "tools/call", { name: "ssh_file_action", arguments: { host_or_id: T, action: "rename", path: "/sftpbox/l5.txt", new_path: "/sftpbox/l5b.txt" } }, adminT);
await call("ssh_get_telemetry", "tools/call", { name: "ssh_get_telemetry", arguments: { host_or_id: T } }, adminT);
await call("ssh_multi_exec cluster", "tools/call", { name: "ssh_multi_exec", arguments: { hosts: ["Cluster A", "Cluster B"], command: "uname -a" } }, adminT);
await call("ssh_list_known_hosts", "tools/call", { name: "ssh_list_known_hosts", arguments: {} }, adminT);
await call("ssh_forget_host_key", "tools/call", { name: "ssh_forget_host_key", arguments: { host_or_id: "binome-e2e-target", port: 2222 } }, adminT);
await call("ssh_list_known_hosts(after)", "tools/call", { name: "ssh_list_known_hosts", arguments: {} }, adminT);

const g = await call("guardrail rm -rf", "tools/call", { name: "ssh_exec", arguments: { host_or_id: T, command: "rm -rf /tmp" } }, adminT);
const s = await call("ro-token ssh_exec", "tools/call", { name: "ssh_exec", arguments: { host_or_id: T, command: "id" } }, roT);

const au = await fetch(`${base}/api/mcp/audit?limit=25`, { headers: { authorization: `Bearer ${adminT}` } });
const rows = await au.json();
console.log("audit rows:", rows.length);
console.log("sample audit:", JSON.stringify(rows.slice(0, 4)));
