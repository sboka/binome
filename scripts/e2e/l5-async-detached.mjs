import fs from "node:fs";
import cp from "node:child_process";
const tok = JSON.parse(fs.readFileSync("l5_tokens.json", "utf8").toString().split("\n").filter(Boolean)[0]).raw_token;
const roTok = JSON.parse(fs.readFileSync("l5_tokens.json", "utf8").toString().split("\n").filter(Boolean)[1]).raw_token;
const base = "http://127.0.0.1:8081";

async function call(name, args, token = tok) {
  const r = await fetch(`${base}/mcp`, { method: "POST", headers: { "content-type": "application/json", authorization: `Bearer ${token}` }, body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } }) });
  const j = await r.json();
  return j.result ?? j.error;
}

async function toolsList() {
  const r = await fetch(`${base}/mcp`, { method: "POST", headers: { "content-type": "application/json", authorization: `Bearer ${tok}` }, body: JSON.stringify({ jsonrpc: "2.0", id: 0, method: "tools/list", params: {} }) });
  return (await r.json()).result;
}

let tools;
for (let i = 0; i < 15; i++) {
  try { tools = await toolsList(); if (tools?.tools) break; } catch (e) {}
  await new Promise(t => setTimeout(t, 1000));
}
console.log("tool count:", tools.tools.length, "has cancel:", tools.tools.some(x => x.name === "ssh_cancel_task"));

const start = await call("ssh_exec_async", { host_or_id: "Live Password", command: "for i in $(seq 1 100); do echo tick-$i; sleep 2; done" });
const sText = start.content[0].text;
console.log("start:", sText.slice(0, 300));
const id = sText.match(/"task_id": "([a-f0-9-]+)"/)[1];
const outPath = sText.match(/"output_path": "([^"]+)"/)[1];
const tbase = outPath.replace(/\.out$/, "");

await new Promise(t => setTimeout(t, 3000));
let g = await call("ssh_get_task", { task_id: id, host_or_id: "Live Password" });
console.log("poll1:", JSON.parse(g.content[0].text).status, "tail:", (JSON.parse(g.content[0].text).tail ?? "").slice(0, 40));

console.log("remote files:", cp.execSync(`docker exec binome-e2e-target sh -c "ls -la ${tbase}.pid ${tbase}.out ${tbase}.cmd"`).toString().replace(/\s+$/, ""));

cp.execSync("docker restart binome-e2e");
await new Promise(t => setTimeout(t, 4000));
g = await call("ssh_get_task", { task_id: id, host_or_id: "Live Password" });
const afterRestart = JSON.parse(g.content[0].text);
console.log("after app restart:", afterRestart.status, "tail:", afterRestart.tail.slice(0, 40));

const cancel = await call("ssh_cancel_task", { task_id: id, host_or_id: "Live Password" });
console.log("cancel:", cancel.content[0].text);

await new Promise(t => setTimeout(t, 1500));
g = await call("ssh_get_task", { task_id: id, host_or_id: "Live Password" });
console.log("post-cancel:", JSON.parse(g.content[0].text).status, "exit_known:", JSON.parse(g.content[0].text).exit_known);

const s2 = await call("ssh_exec_async", { host_or_id: "Live Password", command: "echo hi && sleep 1" });
const id2 = s2.content[0].text.match(/"task_id": "([a-f0-9-]+)"/)[1];
for (let i = 0; i < 10; i++) {
  g = await call("ssh_get_task", { task_id: id2, host_or_id: "Live Password" });
  const st = JSON.parse(g.content[0].text);
  if (st.status !== "running") break;
  await new Promise(t => setTimeout(t, 1500));
}
const fin = JSON.parse(g.content[0].text);
console.log("short task:", fin.status, "exit:", fin.exit_code, "tail:", fin.tail);

const ro = await call("ssh_cancel_task", { task_id: id, host_or_id: "Live Password" }, roTok);
console.log("ro-token cancel:", JSON.stringify(ro).slice(0, 140));

const bad = await call("ssh_get_task", { task_id: "not-a-uuid", host_or_id: "Live Password" });
console.log("bad id:", JSON.stringify(bad).slice(0, 140));

const list = await call("ssh_list_tasks", { limit: 10 });
console.log("list post-restart ids:", list.content[0].text.includes(id), "in-process only as designed");