import fs from "node:fs";
const tok = JSON.parse(fs.readFileSync("l5_tokens.json").toString().split("\n").filter(Boolean)[0]).raw_token;
const r = await fetch("http://127.0.0.1:8081/mcp", { method: "POST", headers: { "content-type": "application/json", authorization: `Bearer ${tok}` }, body: JSON.stringify({ jsonrpc: "2.0", id: 7, method: "tools/call", params: { name: "ssh_exec", arguments: { host_or_id: "Live Password", command: "rm -rf /" } } }) });
const j = await r.json();
console.log(JSON.stringify(j.result ?? j.error));
