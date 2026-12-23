import fs from "node:fs";
const tok = JSON.parse(fs.readFileSync("l5_tokens.json", "utf8").toString().split("\n").filter(Boolean)[0]).raw_token;
const base = "http://127.0.0.1:8081";

async function call(name, args) {
  const r = await fetch(`${base}/mcp`, { method: "POST", headers: { "content-type": "application/json", authorization: `Bearer ${tok}` }, body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } }) });
  const j = await r.json();
  return j.result ?? j.error;
}

const start = await call("ssh_exec_async", { host_or_id: "Live Password", command: "sleep 12 && echo async-task-done", timeout_seconds: 60 });
console.log("start:", JSON.stringify(start));
const id = start.content[0].text.match(/"task_id": "([a-f0-9-]+)"/)[1];

let mid;
await new Promise(t => setTimeout(t, 3000));
mid = await call("ssh_get_task", { task_id: id });
console.log("mid:", JSON.stringify(mid.content[0].text.match(/"status": "\w+"/)[0]));

let done, t0 = Date.now();
while (Date.now() - t0 < 30000) {
  done = await call("ssh_get_task", { task_id: id });
  if (done.content[0].text.includes('"status": "completed"')) break;
  await new Promise(t => setTimeout(t, 2000));
}
console.log("final:", JSON.stringify(JSON.parse(done.content[0].text).stdout ?? done.content[0].text).slice(0, 250));

const list = await call("ssh_list_tasks", { limit: 5 });
console.log("list contains id:", list.content[0].text.includes(id));

const audit = await fetch(`${base}/api/mcp/audit?limit=6`, { headers: { authorization: `Bearer ${tok}` } }).then(r => r.json());
console.log("async audit rows:", audit.filter(a => a.transport === "async").length, JSON.stringify(audit.find(a => a.transport === "async"))?.slice(0, 220));

const roTok = JSON.parse(fs.readFileSync("l5_tokens.json", "utf8").toString().split("\n").filter(Boolean)[1]).raw_token;
const ro = await fetch(`${base}/mcp`, { method: "POST", headers: { "content-type": "application/json", authorization: `Bearer ${roTok}` }, body: JSON.stringify({ jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: "ssh_exec_async", arguments: { host_or_id: "Live Password", command: "id" } } }) }).then(r => r.json());
console.log("ro-token async:", JSON.stringify(ro.result ?? ro.error).slice(0, 150));
