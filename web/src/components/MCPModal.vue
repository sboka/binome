<template>
  <div 
    class="fixed inset-0 z-50 bg-black/75 backdrop-blur-sm flex items-center justify-center p-4 select-none"
    @click.self="$emit('close')"
  >
    <div class="bg-[#1a1d24] border border-[#2e3440] rounded-xl w-full max-w-4xl shadow-2xl overflow-hidden flex flex-col max-h-[88vh]">
      <!-- Header -->
      <div class="flex items-center justify-between px-5 py-3.5 bg-[#14171d] border-b border-[#2e3440]">
        <div class="flex items-center gap-2.5">
          <div class="w-7 h-7 rounded-lg bg-gradient-to-tr from-emerald-600 to-teal-500 flex items-center justify-center text-white shadow">
            <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13 10V3L4 14h7v7l9-11h-7z"/>
            </svg>
          </div>
          <div>
            <div class="flex items-center gap-2">
              <h3 class="text-sm font-bold text-white">SSH MCP &amp; AI Agent Gateway</h3>
              <span class="text-[10px] px-1.5 py-0.5 rounded bg-emerald-950/80 text-emerald-400 border border-emerald-700/50 font-semibold uppercase">Active</span>
            </div>
            <p class="text-[11px] text-gray-400">Universal Model Context Protocol, Token Authentication, &amp; REST Gateway</p>
          </div>
        </div>
        <button @click="$emit('close')" class="text-gray-400 hover:text-white p-1 rounded hover:bg-[#282d37] transition">
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
          </svg>
        </button>
      </div>

      <!-- Navigation Tabs -->
      <div class="flex items-center gap-1 px-3 sm:px-5 pt-2.5 bg-[#161920] border-b border-[#2e3440] text-xs overflow-x-auto scrollbar-none shrink-0">
        <button
          @click="activeTab = 'connect'"
          :class="activeTab === 'connect' ? 'border-emerald-500 text-emerald-400 font-semibold bg-[#1a1d24]' : 'border-transparent text-gray-400 hover:text-gray-200'"
          class="px-3 sm:px-3.5 py-2 border-b-2 rounded-t transition whitespace-nowrap shrink-0"
        >
          Agent Setup &amp; Endpoints
        </button>
        <button
          @click="switchToTokens"
          :class="activeTab === 'tokens' ? 'border-emerald-500 text-emerald-400 font-semibold bg-[#1a1d24]' : 'border-transparent text-gray-400 hover:text-gray-200'"
          class="px-3 sm:px-3.5 py-2 border-b-2 rounded-t transition flex items-center gap-1.5 whitespace-nowrap shrink-0"
        >
          <span>Access Tokens</span>
          <span class="px-1.5 py-0.2 rounded-full bg-[#282d37] text-[10px] text-gray-300">{{ tokens.length }}</span>
        </button>
        <button
          @click="activeTab = 'tools'"
          :class="activeTab === 'tools' ? 'border-emerald-500 text-emerald-400 font-semibold bg-[#1a1d24]' : 'border-transparent text-gray-400 hover:text-gray-200'"
          class="px-3 sm:px-3.5 py-2 border-b-2 rounded-t transition flex items-center gap-1.5 whitespace-nowrap shrink-0"
        >
          <span>MCP Tools &amp; Guardrails</span>
          <span class="px-1.5 py-0.2 rounded-full bg-[#282d37] text-[10px] text-gray-300">{{ tools.length }}</span>
        </button>
        <button
          @click="switchToAudit"
          :class="activeTab === 'audit' ? 'border-emerald-500 text-emerald-400 font-semibold bg-[#1a1d24]' : 'border-transparent text-gray-400 hover:text-gray-200'"
          class="px-3 sm:px-3.5 py-2 border-b-2 rounded-t transition flex items-center gap-1.5 whitespace-nowrap shrink-0"
        >
          <span>Audit Log</span>
          <span class="px-1.5 py-0.2 rounded-full bg-[#282d37] text-[10px] text-gray-300">{{ auditLogs.length }}</span>
        </button>
        <button
          @click="switchToKnownHosts"
          :class="activeTab === 'known_hosts' ? 'border-emerald-500 text-emerald-400 font-semibold bg-[#1a1d24]' : 'border-transparent text-gray-400 hover:text-gray-200'"
          class="px-3 sm:px-3.5 py-2 border-b-2 rounded-t transition flex items-center gap-1.5 whitespace-nowrap shrink-0"
        >
          <span>Known Hosts</span>
          <span class="px-1.5 py-0.2 rounded-full bg-[#282d37] text-[10px] text-gray-300">{{ knownHosts.length }}</span>
        </button>
      </div>

      <!-- Body Content -->
      <div class="p-3 sm:p-5 overflow-y-auto flex-1 space-y-4 select-text">
        <!-- TAB 1: Agent Setup & Endpoints -->
        <div v-if="activeTab === 'connect'" class="space-y-4">
          <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
            <div class="p-3.5 rounded-lg bg-[#12141a] border border-[#2e3440]">
              <div class="text-xs font-semibold text-emerald-400 mb-1">HTTP / SSE MCP Endpoint</div>
              <code class="text-[11px] text-gray-200 break-all">{{ originUrl }}/mcp/sse</code>
              <p class="text-[11px] text-gray-500 mt-1.5">Connect remote AI agents over LAN/container network using MCP SSE transport.</p>
            </div>
            <div class="p-3.5 rounded-lg bg-[#12141a] border border-[#2e3440]">
              <div class="text-xs font-semibold text-blue-400 mb-1">Streamable HTTP JSON-RPC</div>
              <code class="text-[11px] text-gray-200 break-all">POST {{ originUrl }}/mcp</code>
              <p class="text-[11px] text-gray-500 mt-1.5">Direct stateless JSON-RPC 2.0 MCP endpoint (2025-03-26 spec).</p>
            </div>
          </div>

          <!-- Token Auth Advice Alert -->
          <div class="p-3 rounded-lg bg-emerald-950/30 border border-emerald-700/40 flex items-start gap-2.5">
            <svg class="w-4 h-4 text-emerald-400 shrink-0 mt-0.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z"/>
            </svg>
            <div class="text-xs text-emerald-200 leading-relaxed">
              <span class="font-semibold text-white">Seamless Agent Authentication:</span> When Binôme is running with HTTP Basic Auth, generate an <button @click="switchToTokens" class="underline font-semibold text-emerald-300 hover:text-white">Access Token</button>. Agents can authenticate with <code class="bg-[#12141a] px-1 py-0.5 rounded text-emerald-300">Authorization: Bearer &lt;token&gt;</code> or append <code class="bg-[#12141a] px-1 py-0.5 rounded text-emerald-300">?token=&lt;token&gt;</code> without exposing your root password.
            </div>
          </div>

          <!-- Stdio / SSE Config Snippet -->
          <div class="rounded-lg bg-[#12141a] border border-[#2e3440] overflow-hidden">
            <div class="flex items-center justify-between px-3.5 py-2 bg-[#161920] border-b border-[#2e3440]">
              <span class="text-xs font-semibold text-gray-300">Antigravity / Claude Desktop / Cursor Config</span>
              <button
                @click="copyConfig"
                class="px-2.5 py-1 text-[11px] font-medium bg-emerald-600/20 hover:bg-emerald-600/40 text-emerald-300 border border-emerald-500/40 rounded transition"
              >
                {{ copied ? 'Copied!' : 'Copy JSON' }}
              </button>
            </div>
            <pre class="p-3.5 text-[11px] text-gray-300 font-mono overflow-x-auto leading-relaxed">{{ mcpConfigSnippet }}</pre>
          </div>

          <!-- Direct REST API Addon Endpoints -->
          <div class="rounded-lg bg-[#12141a] border border-[#2e3440] p-3.5 space-y-2">
            <div class="text-xs font-semibold text-gray-200">Direct REST API Addon Endpoints</div>
            <div class="grid grid-cols-1 gap-1.5 text-[11px] font-mono">
              <div class="flex items-center justify-between py-1 border-b border-[#2e3440]/50">
                <span class="text-emerald-400">POST /api/ssh/exec</span>
                <span class="text-gray-400">{"host_or_id": "rpi-gateway", "command": "uptime"}</span>
              </div>
              <div class="flex items-center justify-between py-1 border-b border-[#2e3440]/50">
                <span class="text-teal-400">POST /api/ssh/multi-exec</span>
                <span class="text-gray-400">{"folder": "Production", "command": "uptime"}</span>
              </div>
              <div class="flex items-center justify-between py-1 border-b border-[#2e3440]/50">
                <span class="text-blue-400">GET /api/ssh/telemetry?host=rpi-gateway</span>
                <span class="text-gray-400">Live CPU, RAM, Disk, Net Rx/Tx snapshot</span>
              </div>
              <div class="flex items-center justify-between py-1 border-b border-[#2e3440]/50">
                <span class="text-purple-400">GET /api/ssh/sftp/list?host=rpi-gateway&amp;path=/var/log</span>
                <span class="text-gray-400">Stateless SFTP directory listing</span>
              </div>
            </div>
          </div>
        </div>

        <!-- TAB 2: Access Tokens & Permissions -->
        <div v-if="activeTab === 'tokens'" class="space-y-4">
          <!-- Newly Generated / Rotated Token Alert Banner -->
          <div v-if="newlyCreatedToken" class="p-4 rounded-xl bg-emerald-950/40 border border-emerald-500/50 space-y-3">
            <div class="flex items-center justify-between">
              <div class="flex items-center gap-2 text-xs font-semibold text-emerald-300">
                <svg class="w-4 h-4 text-emerald-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7"/>
                </svg>
                <span>Token Ready: {{ newlyCreatedToken.token.name }}</span>
              </div>
              <button @click="newlyCreatedToken = null" class="text-xs text-gray-400 hover:text-white">Dismiss</button>
            </div>

            <p class="text-[11px] text-amber-300 font-medium">
              ⚠️ Copy this token now. For security reasons, it cannot be displayed again!
            </p>

            <div class="flex items-center gap-2">
              <input 
                type="text" 
                readonly 
                :value="newlyCreatedToken.raw_token" 
                class="flex-1 bg-[#12141a] border border-emerald-700/60 rounded px-3 py-1.5 font-mono text-xs text-emerald-200 outline-none select-all"
              />
              <button 
                @click="copyTokenSecret(newlyCreatedToken.raw_token)" 
                class="px-3 py-1.5 text-xs font-semibold bg-emerald-600 hover:bg-emerald-500 text-white rounded transition shadow"
              >
                {{ tokenCopied ? 'Copied!' : 'Copy Secret' }}
              </button>
            </div>

            <!-- Ready-made Snippets -->
            <div class="pt-2 border-t border-emerald-800/40 flex flex-wrap gap-2 text-[11px]">
              <span class="text-gray-400 self-center">Copy Snippet with Token:</span>
              <button 
                @click="copySnippetFor('agy')" 
                class="px-2 py-1 rounded bg-[#161920] hover:bg-[#20242e] text-emerald-300 border border-emerald-700/50 transition"
              >
                Antigravity (~/.gemini/config/mcp_config.json)
              </button>
              <button 
                @click="copySnippetFor('opencode')" 
                class="px-2 py-1 rounded bg-[#161920] hover:bg-[#20242e] text-blue-300 border border-blue-700/50 transition"
              >
                OpenCode (~/.config/opencode/opencode.json)
              </button>
            </div>
          </div>

          <!-- Tokens List Header -->
          <div class="flex items-center justify-between">
            <div>
              <h4 class="text-xs font-semibold text-gray-200">Active API &amp; Agent Tokens</h4>
              <p class="text-[11px] text-gray-400">Tokens authenticate via Bearer header or ?token= URL parameter.</p>
            </div>
            <button 
              @click="showCreateTokenModal = true" 
              class="flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-emerald-600 hover:bg-emerald-500 text-white rounded-lg transition shadow-sm"
            >
              <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/>
              </svg>
              <span>Generate Token</span>
            </button>
          </div>

          <!-- Tokens Table -->
          <div class="rounded-lg border border-[#2e3440] overflow-hidden bg-[#12141a]">
            <table class="w-full text-left text-xs">
              <thead class="bg-[#161920] text-gray-400 border-b border-[#2e3440] font-semibold text-[11px]">
                <tr>
                  <th class="px-3.5 py-2">Token Name &amp; Prefix</th>
                  <th class="px-3.5 py-2">Permissions / Scopes</th>
                  <th class="px-3.5 py-2">Last Used</th>
                  <th class="px-3.5 py-2">Expires</th>
                  <th class="px-3.5 py-2 text-right">Actions</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-[#20242e]">
                <tr v-if="tokens.length === 0">
                  <td colspan="5" class="px-4 py-8 text-center text-gray-500 text-xs">
                    No API tokens found. Click "Generate Token" to create one for your AI agent.
                  </td>
                </tr>
                <tr v-for="tok in tokens" :key="tok.id" class="hover:bg-[#181c24] transition">
                  <td class="px-3.5 py-2.5">
                    <div class="font-medium text-gray-200">{{ tok.name }}</div>
                    <code class="text-[10px] text-gray-400 font-mono">{{ tok.token_prefix }}</code>
                  </td>
                  <td class="px-3.5 py-2.5">
                    <div class="flex flex-wrap gap-1">
                      <span 
                        v-for="p in tok.permissions" 
                        :key="p"
                        :class="getScopeBadgeClass(p)"
                        class="px-1.5 py-0.5 rounded text-[10px] font-mono"
                      >
                        {{ p }}
                      </span>
                    </div>
                  </td>
                  <td class="px-3.5 py-2.5 text-gray-400 text-[11px]">
                    {{ tok.last_used_at ? formatDateTime(tok.last_used_at) : 'Never' }}
                  </td>
                  <td class="px-3.5 py-2.5 text-gray-400 text-[11px]">
                    {{ tok.expires_at ? formatDateTime(tok.expires_at) : 'Never' }}
                  </td>
                  <td class="px-3.5 py-2.5 text-right space-x-2">
                    <button 
                      @click="rotateToken(tok)" 
                      class="px-2 py-1 text-[11px] font-medium bg-amber-600/20 hover:bg-amber-600/40 text-amber-300 border border-amber-500/40 rounded transition"
                      title="Invalidate current secret and generate a new one"
                    >
                      Rotate
                    </button>
                    <button 
                      @click="deleteToken(tok)" 
                      class="px-2 py-1 text-[11px] font-medium bg-red-600/20 hover:bg-red-600/40 text-red-300 border border-red-500/40 rounded transition"
                      title="Revoke and delete this token"
                    >
                      Delete
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- TAB 3: MCP Tools & Guardrails -->
        <div v-if="activeTab === 'tools'" class="space-y-4">
          <!-- Guardrails Status Card -->
          <div class="p-3.5 rounded-lg bg-[#12141a] border border-[#2e3440] flex items-center justify-between">
            <div>
              <div class="text-xs font-semibold text-gray-200">Active Execution Guardrails</div>
              <div class="text-[11px] text-gray-400">Security enforcement applied to all incoming MCP commands and SFTP file writes.</div>
            </div>
            <div class="flex items-center gap-2">
              <span 
                :class="guardrails.read_only ? 'bg-amber-950/80 text-amber-300 border-amber-700/50' : 'bg-emerald-950/80 text-emerald-300 border-emerald-700/50'"
                class="px-2 py-0.5 rounded text-[10px] font-semibold uppercase border"
              >
                {{ guardrails.read_only ? 'Read-Only Mode' : 'Read-Write Allowed' }}
              </span>
              <span 
                :class="guardrails.block_dangerous ? 'bg-emerald-950/80 text-emerald-300 border-emerald-700/50' : 'bg-red-950/80 text-red-300 border-red-700/50'"
                class="px-2 py-0.5 rounded text-[10px] font-semibold uppercase border"
              >
                {{ guardrails.block_dangerous ? 'Safety Filter Active' : 'Filter Disabled' }}
              </span>
            </div>
          </div>

          <!-- Tools Grid -->
          <div class="grid grid-cols-1 md:grid-cols-2 gap-2.5">
            <div 
              v-for="tool in tools" 
              :key="tool.name"
              class="p-3 rounded-lg bg-[#12141a] border border-[#2e3440] hover:border-[#3b4252] transition flex flex-col justify-between"
            >
              <div>
                <div class="flex items-center justify-between mb-1">
                  <span class="text-xs font-mono font-semibold text-emerald-400">{{ tool.name }}</span>
                  <span class="text-[9px] uppercase px-1 rounded bg-[#202530] text-gray-400 font-bold">Tool</span>
                </div>
                <p class="text-[11px] text-gray-400 leading-normal">{{ tool.description }}</p>
              </div>
            </div>
          </div>
        </div>

        <!-- TAB 4: Audit Log -->
        <div v-if="activeTab === 'audit'" class="space-y-3">
          <div class="flex items-center justify-between">
            <div class="text-xs font-semibold text-gray-200">Real-Time Execution Audit Trail</div>
            <button 
              @click="fetchAuditLogs" 
              class="text-xs text-emerald-400 hover:text-emerald-300 flex items-center gap-1 font-medium"
            >
              <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"/>
              </svg>
              <span>Refresh</span>
            </button>
          </div>

          <div class="flex items-center gap-2">
            <input 
              v-model="auditSearch" 
              type="text" 
              placeholder="Search actor, tool, host, summary…" 
              class="flex-1 bg-[#12141a] border border-[#2e3440] rounded px-3 py-1.5 text-xs text-gray-200 outline-none focus:border-emerald-500"
            />
            <select 
              v-model="auditStatusFilter" 
              class="bg-[#12141a] border border-[#2e3440] rounded px-2.5 py-1.5 text-xs text-gray-200 outline-none focus:border-emerald-500"
            >
              <option value="">All statuses</option>
              <option v-for="s in auditStatuses" :key="s" :value="s">{{ s }}</option>
            </select>
            <button 
              @click="copyAuditSummary" 
              class="text-xs flex items-center gap-1 font-medium px-2.5 py-1.5 rounded border shrink-0"
              :class="auditCopied ? 'border-emerald-500 text-emerald-400' : 'border-[#2e3440] text-gray-300 hover:text-emerald-300 hover:border-emerald-500'"
            >
              {{ auditCopied ? 'Copied!' : 'Copy Summary' }}
            </button>
          </div>

          <div class="rounded-lg border border-[#2e3440] overflow-x-auto bg-[#12141a]">
            <table class="w-full text-left text-xs">
              <thead class="bg-[#161920] text-gray-400 border-b border-[#2e3440] font-semibold text-[11px]">
                <tr>
                  <th class="px-3 py-2">Timestamp</th>
                  <th class="px-3 py-2">Actor</th>
                  <th class="px-3 py-2">Tool</th>
                  <th class="px-3 py-2">Target Host</th>
                  <th class="px-3 py-2">Summary</th>
                  <th class="px-3 py-2 text-right">Status</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-[#20242e] font-mono text-[11px]">
                <tr v-if="filteredAuditLogs.length === 0">
                  <td colspan="6" class="px-4 py-8 text-center text-gray-500 text-xs font-sans">
                    {{ auditLogs.length === 0 ? 'No MCP actions recorded yet.' : 'No audit entries match the current filter.' }}
                  </td>
                </tr>
                <tr v-for="log in filteredAuditLogs" :key="log.id" class="hover:bg-[#181c24] transition">
                  <td class="px-3 py-2 text-gray-400 whitespace-nowrap">{{ formatTime(log.timestamp) }}</td>
                  <td class="px-3 py-2 text-gray-300" :title="log.client_ip ? `${log.actor || log.transport} (${log.client_ip})` : (log.actor || log.transport)">
                    <span class="px-1.5 py-0.5 rounded bg-[#202530] text-[10px] font-bold">{{ log.actor || log.transport }}</span>
                  </td>
                  <td class="px-3 py-2 text-emerald-400 font-semibold">{{ log.tool_name }}</td>
                  <td class="px-3 py-2 text-gray-200">{{ log.target_host || '—' }}</td>
                  <td class="px-3 py-2 text-gray-400 max-w-xs truncate" :title="log.summary">{{ log.summary || '—' }}</td>
                  <td class="px-3 py-2 text-right">
                    <span 
                      :class="log.status === 'ok' ? 'text-emerald-400' : 'text-red-400 font-bold'"
                      class="text-[11px] uppercase font-bold"
                    >
                      {{ log.status }}
                    </span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- TAB 5: Trusted SSH Host Keys (TOFU) -->
        <div v-if="activeTab === 'known_hosts'" class="space-y-3">
          <div class="flex items-center justify-between">
            <div>
              <div class="text-xs font-semibold text-gray-200">Trusted SSH Host Keys (Trust-On-First-Use)</div>
              <div class="text-[11px] text-gray-400">Host keys are pinned on first connection. If a server is reinstalled and its key changes, forget the old entry here to re-trust.</div>
            </div>
            <button
              @click="fetchKnownHosts"
              class="text-xs text-emerald-400 hover:text-emerald-300 flex items-center gap-1 font-medium shrink-0"
            >
              <span>Refresh</span>
            </button>
          </div>

          <div class="rounded-lg border border-[#2e3440] overflow-x-auto bg-[#12141a]">
            <table class="w-full text-left text-xs">
              <thead class="bg-[#161920] text-gray-400 border-b border-[#2e3440] font-semibold text-[11px]">
                <tr>
                  <th class="px-3 py-2">Host</th>
                  <th class="px-3 py-2">Key Type</th>
                  <th class="px-3 py-2">SHA-256 Fingerprint</th>
                  <th class="px-3 py-2">Last Verified</th>
                  <th class="px-3 py-2 text-right">Action</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-[#20242e] font-mono text-[11px]">
                <tr v-if="knownHosts.length === 0">
                  <td colspan="5" class="px-4 py-8 text-center text-gray-500 text-xs font-sans">
                    No SSH host keys recorded yet. Keys are added automatically on first connection.
                  </td>
                </tr>
                <tr v-for="kh in knownHosts" :key="kh.id" class="hover:bg-[#181c24] transition">
                  <td class="px-3 py-2 text-gray-200">{{ kh.host }}:{{ kh.port }}</td>
                  <td class="px-3 py-2 text-blue-300">{{ kh.key_type }}</td>
                  <td class="px-3 py-2 text-gray-400 truncate max-w-xs" :title="kh.fingerprint">{{ kh.fingerprint }}</td>
                  <td class="px-3 py-2 text-gray-400 whitespace-nowrap">{{ formatDateTime(kh.last_seen) }}</td>
                  <td class="px-3 py-2 text-right">
                    <button
                      @click="forgetKnownHost(kh)"
                      class="px-2 py-1 text-[11px] bg-red-950/60 hover:bg-red-900/70 text-red-300 border border-red-800/50 rounded transition font-sans"
                      title="Forget this host key so the next connection trusts the new key"
                    >
                      Forget Key
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- Footer -->
      <div class="px-5 py-3 bg-[#14171d] border-t border-[#2e3440] flex items-center justify-end">
        <button 
          @click="$emit('close')" 
          class="px-4 py-1.5 text-xs font-medium bg-[#282d37] hover:bg-[#343b49] text-gray-200 rounded-lg border border-[#3b4252] transition"
        >
          Close
        </button>
      </div>
    </div>

    <!-- Generate Token Sub-Modal -->
    <div 
      v-if="showCreateTokenModal" 
      class="fixed inset-0 z-60 bg-black/80 flex items-center justify-center p-4"
      @click.self="showCreateTokenModal = false"
    >
      <div class="bg-[#1a1d24] border border-[#2e3440] rounded-xl w-full max-w-md shadow-2xl p-5 space-y-4 text-xs">
        <div class="flex items-center justify-between border-b border-[#2e3440] pb-3">
          <h4 class="font-bold text-white text-sm">Generate Access Token</h4>
          <button @click="showCreateTokenModal = false" class="text-gray-400 hover:text-white">✕</button>
        </div>

        <div>
          <label class="block text-gray-300 font-medium mb-1">Token Name / Purpose</label>
          <input 
            v-model="newTokenForm.name" 
            type="text" 
            placeholder="e.g. Antigravity Agent, Cursor, CI/CD" 
            class="w-full bg-[#12141a] border border-[#2e3440] rounded px-3 py-1.5 text-gray-200 outline-none focus:border-emerald-500"
          />
        </div>

        <div>
          <label class="block text-gray-300 font-medium mb-1">Permission Preset</label>
          <select 
            v-model="newTokenForm.preset" 
            @change="applyPreset"
            class="w-full bg-[#12141a] border border-[#2e3440] rounded px-2.5 py-1.5 text-gray-200 outline-none focus:border-emerald-500"
          >
            <option value="agent_write">AI Agent: Read &amp; Write (mcp:read, mcp:write, ssh:exec, sftp:read)</option>
            <option value="agent_safe">AI Agent: Safe Read-Only (mcp:read, sftp:read, sessions:read)</option>
            <option value="admin">Full Administrator (admin - all endpoints)</option>
            <option value="custom">Custom Permissions...</option>
          </select>
        </div>

        <!-- Custom Scopes Checkboxes -->
        <div v-if="newTokenForm.preset === 'custom'" class="bg-[#12141a] p-3 rounded border border-[#2e3440] space-y-1.5">
          <label v-for="scope in allScopes" :key="scope.id" class="flex items-center gap-2 cursor-pointer text-gray-300">
            <input 
              type="checkbox" 
              :value="scope.id" 
              v-model="newTokenForm.permissions" 
              class="rounded bg-[#1a1d24] border-[#3b4252] text-emerald-600 focus:ring-0"
            />
            <span class="font-mono text-[11px]">{{ scope.id }}</span>
            <span class="text-gray-500 text-[10px]">({{ scope.label }})</span>
          </label>
        </div>

        <div>
          <label class="block text-gray-300 font-medium mb-1">Expiration</label>
          <select 
            v-model="newTokenForm.expiresInDays" 
            class="w-full bg-[#12141a] border border-[#2e3440] rounded px-2.5 py-1.5 text-gray-200 outline-none focus:border-emerald-500"
          >
            <option :value="0">Never expires</option>
            <option :value="30">30 days</option>
            <option :value="90">90 days</option>
            <option :value="365">1 year</option>
          </select>
        </div>

        <div class="flex items-center justify-end gap-2 pt-2 border-t border-[#2e3440]">
          <button 
            @click="showCreateTokenModal = false" 
            class="px-3 py-1.5 text-gray-400 hover:text-white"
          >
            Cancel
          </button>
          <button 
            @click="submitCreateToken" 
            class="px-4 py-1.5 bg-emerald-600 hover:bg-emerald-500 text-white rounded font-medium shadow"
          >
            Generate
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, onMounted } from 'vue'

defineEmits(['close'])

const activeTab = ref('connect')
const tools = ref([])
const guardrails = ref({ block_dangerous: true, read_only: false })
const auditLogs = ref([])
const auditSearch = ref('')
const auditStatusFilter = ref('')
const auditCopied = ref(false)

const auditStatuses = computed(() => [...new Set(auditLogs.value.map(l => l.status).filter(Boolean))])

const filteredAuditLogs = computed(() => {
  const q = auditSearch.value.trim().toLowerCase()
  return auditLogs.value.filter(l => {
    if (auditStatusFilter.value && l.status !== auditStatusFilter.value) return false
    if (!q) return true
    const hay = [l.actor, l.transport, l.tool_name, l.target_host, l.summary, l.status]
      .map(v => (v || '').toLowerCase()).join(' ')
    return hay.includes(q)
  })
})

function copyAuditSummary() {
  const header = 'Timestamp\tActor\tTool\tTarget Host\tSummary\tStatus'
  const rows = filteredAuditLogs.value.map(l => [
    formatTime(l.timestamp),
    l.actor || l.transport || '',
    l.tool_name || '',
    l.target_host || '',
    (l.summary || '').replace(/\t/g, ' '),
    l.status || '',
  ].join('\t'))
  navigator.clipboard.writeText([header, ...rows].join('\n'))
  auditCopied.value = true
  setTimeout(() => { auditCopied.value = false }, 2000)
}
const knownHosts = ref([])
const tokens = ref([])
const copied = ref(false)
const tokenCopied = ref(false)
const newlyCreatedToken = ref(null)
const showCreateTokenModal = ref(false)

const allScopes = [
  { id: 'admin', label: 'Full administrative access' },
  { id: 'mcp:read', label: 'MCP sessions & telemetry inspection' },
  { id: 'mcp:write', label: 'MCP command execution & file modification' },
  { id: 'ssh:exec', label: 'Direct REST command execution & terminal' },
  { id: 'sftp:read', label: 'SFTP directory & file reading' },
  { id: 'sftp:write', label: 'SFTP file upload & modification' },
  { id: 'sessions:read', label: 'View saved session bookmarks' },
  { id: 'sessions:write', label: 'Create, edit, import & delete sessions' },
  { id: 'audit:read', label: 'Read the activity audit trail' },
]

const newTokenForm = ref({
  name: '',
  preset: 'agent_write',
  permissions: ['mcp:read', 'mcp:write', 'ssh:exec', 'sftp:read'],
  expiresInDays: 0
})

const originUrl = computed(() => window.location.origin)

const mcpConfigSnippet = computed(() => {
  return JSON.stringify({
    mcpServers: {
      "binome-ssh": {
        command: "binome",
        args: ["mcp", "--db", "/data/binome.db"]
      },
      "binome-remote": {
        url: `${originUrl.value}/mcp/sse`
      }
    }
  }, null, 2)
})

function applyPreset() {
  if (newTokenForm.value.preset === 'agent_write') {
    newTokenForm.value.permissions = ['mcp:read', 'mcp:write', 'ssh:exec', 'sftp:read']
  } else if (newTokenForm.value.preset === 'agent_safe') {
    newTokenForm.value.permissions = ['mcp:read', 'sftp:read', 'sessions:read']
  } else if (newTokenForm.value.preset === 'admin') {
    newTokenForm.value.permissions = ['admin']
  }
}

async function fetchTokens() {
  try {
    const res = await fetch('/api/tokens')
    if (res.ok) {
      tokens.value = await res.json()
    }
  } catch (e) {
    console.error('Failed to load tokens:', e)
  }
}

async function submitCreateToken() {
  try {
    const res = await fetch('/api/tokens', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: newTokenForm.value.name || 'API Token',
        permissions: newTokenForm.value.permissions,
        expires_in_days: newTokenForm.value.expiresInDays
      })
    })
    if (res.ok) {
      const data = await res.json()
      newlyCreatedToken.value = data
      showCreateTokenModal.value = false
      newTokenForm.value.name = ''
      fetchTokens()
    } else {
      alert('Failed to create token')
    }
  } catch (err) {
    console.error('Create token error:', err)
  }
}

async function rotateToken(tok) {
  if (!confirm(`Are you sure you want to rotate "${tok.name}"? The previous secret will be invalidated immediately.`)) {
    return
  }

  try {
    const res = await fetch(`/api/tokens/${tok.id}/rotate`, { method: 'POST' })
    if (res.ok) {
      const data = await res.json()
      newlyCreatedToken.value = data
      fetchTokens()
    } else {
      alert('Failed to rotate token')
    }
  } catch (err) {
    console.error('Rotate token error:', err)
  }
}

async function deleteToken(tok) {
  if (!confirm(`Permanently delete token "${tok.name}"?`)) {
    return
  }
  try {
    const res = await fetch(`/api/tokens/${tok.id}`, { method: 'DELETE' })
    if (res.ok) {
      if (newlyCreatedToken.value && newlyCreatedToken.value.token.id === tok.id) {
        newlyCreatedToken.value = null
      }
      fetchTokens()
    }
  } catch (err) {
    console.error('Delete token error:', err)
  }
}

function copyTokenSecret(secret) {
  navigator.clipboard.writeText(secret)
  tokenCopied.value = true
  setTimeout(() => {
    tokenCopied.value = false
  }, 2500)
}

function copySnippetFor(target) {
  if (!newlyCreatedToken.value) return
  const token = newlyCreatedToken.value.raw_token

  let snippet = ''
  if (target === 'agy') {
    snippet = JSON.stringify({
      mcpServers: {
        "binome-remote": {
          url: `${originUrl.value}/mcp/sse?token=${token}`
        }
      }
    }, null, 2)
  } else if (target === 'opencode') {
    snippet = JSON.stringify({
      mcp: {
        "binome-remote": {
          type: "remote",
          url: `${originUrl.value}/mcp/sse`,
          enabled: true,
          headers: {
            Authorization: `Bearer ${token}`
          }
        }
      }
    }, null, 2)
  }

  navigator.clipboard.writeText(snippet)
  alert(`Copied ${target.toUpperCase()} configuration snippet to clipboard!`)
}

function getScopeBadgeClass(scope) {
  if (scope === 'admin') return 'bg-purple-950/80 text-purple-300 border border-purple-700/50'
  if (scope.includes('write') || scope.includes('exec')) return 'bg-amber-950/80 text-amber-300 border border-amber-700/50'
  return 'bg-blue-950/80 text-blue-300 border border-blue-700/50'
}

async function fetchTools() {
  try {
    const res = await fetch('/api/mcp/tools')
    if (res.ok) {
      const data = await res.json()
      tools.value = data.tools || []
      if (data.guardrails) {
        guardrails.value = data.guardrails
      }
    }
  } catch (e) {
    console.error('Failed to load MCP tools:', e)
  }
}

async function fetchAuditLogs() {
  try {
    const res = await fetch('/api/mcp/audit?limit=100')
    if (res.ok) {
      auditLogs.value = await res.json()
    }
  } catch (e) {
    console.error('Failed to load MCP audit logs:', e)
  }
}

function switchToTokens() {
  activeTab.value = 'tokens'
  fetchTokens()
}

function switchToAudit() {
  activeTab.value = 'audit'
  fetchAuditLogs()
}

async function fetchKnownHosts() {
  try {
    const res = await fetch('/api/known-hosts')
    if (res.ok) {
      knownHosts.value = await res.json()
    }
  } catch (e) {
    console.error('Failed to load known hosts:', e)
  }
}

async function forgetKnownHost(kh) {
  try {
    const res = await fetch('/api/known-hosts/forget', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ host_or_id: kh.host, port: kh.port })
    })
    if (res.ok) {
      await fetchKnownHosts()
    }
  } catch (e) {
    console.error('Failed to forget known host:', e)
  }
}

function switchToKnownHosts() {
  activeTab.value = 'known_hosts'
  fetchKnownHosts()
}

function copyConfig() {
  navigator.clipboard.writeText(mcpConfigSnippet.value)
  copied.value = true
  setTimeout(() => {
    copied.value = false
  }, 2000)
}

function formatTime(ts) {
  if (!ts) return ''
  const d = new Date(ts)
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

function formatDateTime(ts) {
  if (!ts) return ''
  const d = new Date(ts)
  return d.toLocaleDateString([], { month: 'short', day: 'numeric', year: 'numeric' })
}

onMounted(() => {
  fetchTools()
  fetchAuditLogs()
  fetchTokens()
  fetchKnownHosts()
})
</script>
