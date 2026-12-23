// L5 SSE MCP client: node mcp-sse-client.mjs <base-url> <token>
// Connects /mcp/sse?token=..., POSTs JSON-RPC to /mcp/message?token=..., prints results.
const [base, token] = process.argv.slice(2);
let nextId = 0;

const sse = await fetch(`${base}/mcp/sse?token=${encodeURIComponent(token)}`);
if (!sse.ok) { console.error("SSE connect failed:", sse.status); process.exit(1); }

const reader = sse.body.getReader();
const dec = new TextDecoder();
let buf = "";
const events = [];
let msgPath = null;

(async () => {
  outer: while (true) {
    const { value, done } = await reader.read();
    if (done) break outer;
    buf += new TextDecoder().decode(value);
    let idx;
    while ((idx = buf.indexOf("\n\n")) >= 0) {
      const chunk = buf.slice(0, idx); buf = buf.slice(idx + 2);
      for (const line of chunk.split("\n")) {
        if (line.startsWith("data:")) {
          const payload = line.slice(5).trim();
          try { events.push(JSON.parse(payload)); }
          catch { if (payload.startsWith("/")) msgPath = payload; }
        }
      }
    }
  }
})();

function take(id) {
  for (let i = 0; i < events.length; i++)
    if (events[i] && events[i].id === id) return events.splice(i, 1)[0];
  return null;
}

async function rpc(method, params) {
  const id = nextId++;
  while (msgPath === null) await new Promise((p) => setTimeout(() => p(), 100));
  const sep = msgPath.includes("?") ? "&" : "?";
  const r = await fetch(`${base}${msgPath}${sep}token=${encodeURIComponent(token)}`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ jsonrpc: "2.0", id, method, params }),
  });
  const body = await r.json();
  const status = r.status;
  console.log("POST-body:", JSON.stringify(body).slice(0, 200));
  for (let t = 0; t < 50 && !take(id); t++) await new Promise((p) => setTimeout(() => p(), 100));
  const res = take(id);
  console.log(`${status} ${method}:`, JSON.stringify(res ?? { note: "no SSE reply" }));
  return res;
}

const r1 = await rpc("initialize", { protocolVersion: "2024-11-05", clientInfo: { name: "binome-e2e" }, capabilities: {} });
const r2 = await rpc("tools/list", {});
console.log("tools:", r2?.result?.tools?.length ?? "?");
const r3 = await rpc("tools/call", { name: "ssh_exec", arguments: { host_or_id: "Live Password", command: "uname -a" } });
