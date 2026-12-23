import fs from "node:fs";
import cp from "node:child_process";
const tok = JSON.parse(fs.readFileSync("l5_tokens.json", "utf8").toString().split("\n").filter(Boolean)[0]).raw_token;
const base = "http://127.0.0.1:8081";

async function call(name, args) {
  const r = await fetch(`${base}/mcp`, { method: "POST", headers: { "content-type": "application/json", authorization: `Bearer ${tok}` }, body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } }) });
  const j = await r.json();
  return j.result ?? j.error;
}

// Regression: commands containing single quotes must survive the nohup launch quoting
// (tasks.go shq used to emit '\\' instead of the POSIX '\'' escape).
const command = "echo \"it's works\"; echo 'single ok'; echo 'it'\\''s bash-safe'; grep -c 'pat[q]ern' /dev/null || true";

const start = await call("ssh_exec_async", { host_or_id: "Live Password", command });
const sText = start.content[0].text;
const id = sText.match(/"task_id": "([a-f0-9-]+)"/)[1];
const outPath = sText.match(/"output_path": "([^"]+)"/)[1];
const tbase = outPath.replace(/\.out$/, "");
console.log("started task:", id);
console.log("sent command:", JSON.stringify(command));

let fin;
for (let i = 0; i < 15; i++) {
  const g = await call("ssh_get_task", { task_id: id, host_or_id: "Live Password" });
  fin = JSON.parse(g.content[0].text);
  if (fin.status !== "running") break;
  await new Promise(t => setTimeout(t, 1500));
}
console.log("status:", fin.status, "exit:", fin.exit_code, "tail:", JSON.stringify(fin.tail));

const cmdFile = cp.execSync(`docker exec binome-e2e-target cat ${tbase}.cmd`).toString().replace(/\r/g, "");
const checks = [
  ["exit code 0", fin.exit_code === 0],
  ["tail has it's works", fin.tail.includes("it's works")],
  ["tail has single ok", fin.tail.includes("single ok")],
  ["tail has it's bash-safe", fin.tail.includes("it's bash-safe")],
  ["tail has no stray backslash-quote", !fin.tail.includes("\\'")],
  [".cmd file byte-exact", cmdFile === command],
];
let fail = 0;
for (const [name, ok] of checks) {
  console.log(ok ? "PASS" : "FAIL", "-", name);
  if (!ok) fail++;
}
console.log("cmd file:", JSON.stringify(cmdFile));
console.log(fail === 0 ? "L5 ASYNC QUOTING: ALL PASS" : `L5 ASYNC QUOTING: ${fail} FAILED`);
process.exit(fail === 0 ? 0 : 1);
