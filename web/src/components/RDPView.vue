<template>
  <div ref="rootRef" class="w-full h-full bg-[#12141a] flex flex-col overflow-hidden select-none">
    <!-- Top RDP Toolbar -->
    <div class="h-9 bg-[#1a1d24] border-b border-[#2e3440] px-3 flex items-center justify-between gap-2 shrink-0 text-xs">
      <div class="flex items-center gap-2 min-w-0">
        <!-- Status Dot -->
        <span
          class="w-2 h-2 rounded-full shrink-0"
          :class="{
            'bg-emerald-400 shadow-[0_0_6px_rgba(52,211,153,0.7)]': status === 'connected',
            'bg-amber-400 animate-pulse': status === 'connecting' || status === 'loading',
            'bg-red-500': status === 'error',
            'bg-gray-500': status === 'idle' || status === 'disconnected'
          }"
        ></span>
        <span class="font-semibold text-gray-100 truncate">{{ session.name }}</span>
        <span class="text-[11px] text-gray-400 font-mono hidden sm:inline truncate">
          {{ session.host }}:{{ session.port || 3389 }}
        </span>
        <span
          class="px-1.5 py-0.5 rounded text-[10px] font-semibold uppercase tracking-wide shrink-0"
          :class="{
            'bg-emerald-950/80 text-emerald-300 border border-emerald-700/50': status === 'connected',
            'bg-amber-950/80 text-amber-300 border border-amber-700/50': status === 'connecting' || status === 'loading',
            'bg-red-950/80 text-red-300 border border-red-700/50': status === 'error',
            'bg-[#252a34] text-gray-400 border border-[#343b49]': status === 'idle' || status === 'disconnected'
          }"
        >
          {{ statusLabel }}
        </span>
      </div>

      <!-- Toolbar Controls -->
      <div class="flex items-center gap-1.5 shrink-0">
        <template v-if="status === 'connected'">
          <!-- Scale Selector -->
          <select
            v-model="scaleMode"
            @change="applyScaleMode"
            class="bg-[#12141a] text-gray-200 border border-[#2e3440] rounded px-1.5 py-1 text-[11px] focus:outline-none focus:border-purple-500"
            title="Display Scaling"
          >
            <option value="fit">Scale: Fit</option>
            <option value="full">Scale: Full</option>
            <option value="real">Scale: 1:1</option>
          </select>

          <!-- Ctrl+Alt+Del -->
          <button
            @click="sendCtrlAltDel"
            class="px-2 py-1 bg-[#252a34] hover:bg-[#313846] text-gray-200 border border-[#343b49] rounded text-[11px] font-medium transition"
            title="Send Ctrl+Alt+Del to remote desktop"
          >
            Ctrl+Alt+Del
          </button>

          <!-- Clipboard Toggle / Manual Sync -->
          <button
            @click="toggleClipboard"
            class="px-2 py-1 rounded text-[11px] font-medium border transition"
            :class="clipboardEnabled
              ? 'bg-purple-950/60 text-purple-200 border-purple-600/50 hover:bg-purple-900/60'
              : 'bg-[#252a34] text-gray-400 border-[#343b49] hover:text-gray-200'"
            :title="clipboardEnabled ? 'Clipboard sync enabled (click to disable)' : 'Clipboard sync disabled (click to enable)'"
          >
            Clipboard: {{ clipboardEnabled ? 'ON' : 'OFF' }}
          </button>

          <button
            v-if="clipboardEnabled && remoteClipboardReady"
            @click="copyRemoteClipboard"
            class="px-2 py-1 bg-purple-600 hover:bg-purple-500 text-white rounded text-[11px] font-medium transition"
            title="Save remote clipboard data to local clipboard"
          >
            Copy Remote
          </button>

          <!-- Fullscreen -->
          <button
            @click="toggleFullscreen"
            class="p-1 bg-[#252a34] hover:bg-[#313846] text-gray-300 hover:text-white border border-[#343b49] rounded transition"
            :title="isFullscreen ? 'Exit Fullscreen' : 'Fullscreen'"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 8V4m0 0h4M4 4l5 5m11-1V4m0 0h-4m4 0l-5 5M4 16v4m0 0h4m-4 0l5-5m11 5l-5-5m5 5v-4m0 4h-4"/>
            </svg>
          </button>

          <!-- Disconnect -->
          <button
            @click="disconnect"
            class="px-2.5 py-1 bg-red-900/70 hover:bg-red-700 text-red-100 border border-red-600/50 rounded text-[11px] font-semibold transition"
          >
            Disconnect
          </button>
        </template>

        <!-- Native .rdp Fallback Button (always accessible) -->
        <button
          @click="downloadRdpFile"
          class="px-2 py-1 bg-[#252a34] hover:bg-[#313846] text-gray-300 hover:text-white border border-[#343b49] rounded text-[11px] font-medium transition flex items-center gap-1"
          title="Download .rdp file for native OS Remote Desktop client"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4"/>
          </svg>
          <span class="hidden md:inline">Native .rdp</span>
        </button>
      </div>
    </div>

    <!-- Warning / Error Status Banner -->
    <div
      v-if="errorMessage || warningMessage"
      class="px-3 py-2 text-xs flex items-center justify-between gap-2 shrink-0 border-b"
      :class="errorMessage
        ? 'bg-red-950/80 border-red-800/60 text-red-200'
        : 'bg-amber-950/70 border-amber-800/60 text-amber-200'"
    >
      <span class="truncate">{{ errorMessage || warningMessage }}</span>
      <button
        @click="errorMessage = ''; warningMessage = ''"
        class="text-current opacity-70 hover:opacity-100 px-1"
        title="Dismiss"
      >
        ✕
      </button>
    </div>

    <!-- Main Viewport Area -->
    <div class="flex-1 relative overflow-hidden bg-[#0e1015] min-h-0">
      <!-- IronRDP Canvas Host (kept mounted while active) -->
      <div
        ref="canvasHostRef"
        v-show="status === 'connected'"
        class="w-full h-full flex items-center justify-center overflow-hidden"
      ></div>

      <!-- Connecting / Loading Overlay -->
      <div
        v-if="status === 'loading' || status === 'connecting'"
        class="absolute inset-0 flex flex-col items-center justify-center bg-[#12141a]/95 z-10 p-6 text-center space-y-4"
      >
        <div class="w-10 h-10 rounded-full border-2 border-purple-500 border-t-transparent animate-spin"></div>
        <div>
          <p class="text-sm font-semibold text-white">
            {{ status === 'loading' ? 'Loading IronRDP WebAssembly Client...' : 'Connecting to RDP Server...' }}
          </p>
          <p class="text-xs text-gray-400 font-mono mt-1">
            {{ session.host }}:{{ session.port || 3389 }}
          </p>
        </div>
        <button
          @click="disconnect"
          class="px-3 py-1.5 bg-[#252a34] hover:bg-[#313846] text-gray-300 rounded-lg text-xs font-medium border border-[#343b49] transition"
        >
          Cancel
        </button>
      </div>

      <!-- Pre-Connect / Disconnected / Credential Prompt Card -->
      <div
        v-if="status === 'idle' || status === 'disconnected' || status === 'error'"
        class="absolute inset-0 flex items-center justify-center p-6 overflow-y-auto"
      >
        <div class="max-w-md w-full bg-[#1a1d24] border border-[#2e3440] rounded-xl p-6 shadow-2xl space-y-5">
          <!-- Icon & Header -->
          <div class="flex items-center gap-3.5">
            <div class="w-12 h-12 rounded-xl bg-purple-900/30 border border-purple-500/40 text-purple-400 flex items-center justify-center shrink-0 shadow-inner">
              <svg class="w-6 h-6" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9.75 17L9 20l-1 1h8l-1-1-.75-3M3 13h18M5 17h14a2 2 0 002-2V5a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z"/>
              </svg>
            </div>
            <div class="text-left min-w-0">
              <h2 class="text-base font-bold text-white truncate">{{ session.name }}</h2>
              <p class="text-xs text-gray-400 font-mono truncate">{{ session.host }}:{{ session.port || 3389 }}</p>
            </div>
          </div>

          <!-- Connection Details Box -->
          <div class="bg-[#12141a] rounded-lg p-3 text-xs font-mono text-left space-y-1.5 border border-[#2e3440]">
            <div class="flex justify-between">
              <span class="text-gray-500">Protocol:</span>
              <span class="text-purple-400 font-bold">RDP (IronRDP WASM)</span>
            </div>
            <div class="flex justify-between">
              <span class="text-gray-500">Target:</span>
              <span class="text-gray-200">{{ session.host }}:{{ session.port || 3389 }}</span>
            </div>
            <div class="flex justify-between">
              <span class="text-gray-500">Username:</span>
              <span class="text-gray-200">{{ credUsername || session.username || 'Not set' }}</span>
            </div>
            <div class="flex justify-between">
              <span class="text-gray-500">Saved Password:</span>
              <span :class="hasSavedPassword ? 'text-emerald-400' : 'text-amber-400'">
                {{ hasSavedPassword ? 'Stored (encrypted)' : 'Prompt required' }}
              </span>
            </div>
          </div>

          <!-- Optional / Required Credential Prompt -->
          <form v-if="showCredentialForm" @submit.prevent="connectInBrowser" class="space-y-3 text-left">
            <div>
              <label class="block text-[11px] text-gray-400 mb-1">Username</label>
              <input
                v-model="credUsername"
                type="text"
                autocomplete="username"
                placeholder="Administrator or DOMAIN\\user"
                class="w-full px-3 py-1.5 bg-[#12141a] border border-[#2e3440] focus:border-purple-500 rounded-lg text-xs text-gray-100 focus:outline-none"
                required
              />
            </div>
            <div>
              <label class="block text-[11px] text-gray-400 mb-1">Password</label>
              <input
                v-model="credPassword"
                type="password"
                autocomplete="current-password"
                placeholder="Enter RDP password"
                class="w-full px-3 py-1.5 bg-[#12141a] border border-[#2e3440] focus:border-purple-500 rounded-lg text-xs text-gray-100 focus:outline-none"
                required
              />
            </div>
            <div>
              <label class="block text-[11px] text-gray-400 mb-1">Domain (optional)</label>
              <input
                v-model="credDomain"
                type="text"
                placeholder="WORKGROUP or corp.local"
                class="w-full px-3 py-1.5 bg-[#12141a] border border-[#2e3440] focus:border-purple-500 rounded-lg text-xs text-gray-100 focus:outline-none"
              />
            </div>
          </form>

          <!-- Action Buttons -->
          <div class="space-y-2.5">
            <button
              @click="connectInBrowser"
              :disabled="!canConnectInBrowser"
              class="w-full py-2.5 px-4 bg-purple-600 hover:bg-purple-500 disabled:opacity-50 disabled:cursor-not-allowed text-white rounded-lg text-xs font-semibold shadow transition flex items-center justify-center gap-2"
            >
              <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M14.752 11.168l-3.197-2.132A1 1 0 0010 9.87v4.263a1 1 0 001.555.832l3.197-2.132a1 1 0 000-1.664z"/>
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M21 12a9 9 0 11-18 0 9 9 0 0118 0z"/>
              </svg>
              <span>{{ status === 'disconnected' || status === 'error' ? 'Reconnect in Browser' : 'Connect in Browser' }}</span>
            </button>

            <button
              v-if="hasSavedPassword && !showCredentialForm"
              @click="showCredentialForm = true"
              type="button"
              class="w-full py-1.5 px-3 text-[11px] text-gray-400 hover:text-gray-200 transition"
            >
              Use different credentials...
            </button>

            <div class="relative py-1">
              <div class="absolute inset-0 flex items-center">
                <div class="w-full border-t border-[#2e3440]"></div>
              </div>
              <div class="relative flex justify-center text-[10px] uppercase tracking-wider">
                <span class="bg-[#1a1d24] px-2 text-gray-500">Fallback</span>
              </div>
            </div>

            <button
              @click="downloadRdpFile"
              type="button"
              class="w-full py-2 px-4 bg-[#252a34] hover:bg-[#313846] text-gray-200 border border-[#343b49] rounded-lg text-xs font-semibold transition flex items-center justify-center gap-2"
            >
              <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4"/>
              </svg>
              <span>Launch via Native RDP Client (.rdp)</span>
            </button>

            <p class="text-[10px] text-gray-500 text-center">
              In-browser RDP runs IronRDP (WebAssembly) over Binôme's RDCleanPath WebSocket proxy. Use the native .rdp fallback for full OS hardware acceleration.
            </p>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
// Module-level singleton so IronRDP WASM is lazily loaded and initialized only once.
let ironRdpPromise = null

function loadIronRDP() {
  if (!ironRdpPromise) {
    ironRdpPromise = (async () => {
      await import('@devolutions/iron-remote-desktop')
      const rdpMod = await import('@devolutions/iron-remote-desktop-rdp')
      await rdpMod.init('WARN')
      return rdpMod
    })().catch((err) => {
      ironRdpPromise = null
      throw err
    })
  }
  return ironRdpPromise
}
</script>

<script setup>
import { ref, computed, onMounted, onUnmounted } from 'vue'

const props = defineProps({
  session: {
    type: Object,
    required: true
  }
})

const rootRef = ref(null)
const canvasHostRef = ref(null)

// Connection state: 'idle' | 'loading' | 'connecting' | 'connected' | 'disconnected' | 'error'
const status = ref('idle')
const errorMessage = ref('')
const warningMessage = ref('')

// Display & feature state
const scaleMode = ref('fit')
const clipboardEnabled = ref(true)
const remoteClipboardReady = ref(false)
const isFullscreen = ref(false)

// Credential prompt state
const hasSavedPassword = computed(() => Boolean(props.session?.password))
const showCredentialForm = ref(!props.session?.password)
const credUsername = ref(props.session?.username || '')
const credPassword = ref('')
const credDomain = ref('')

const canConnectInBrowser = computed(() => {
  if (!props.session?.id) return false
  if (showCredentialForm.value) {
    return Boolean(credUsername.value.trim() && credPassword.value)
  }
  return true
})

const statusLabel = computed(() => {
  switch (status.value) {
    case 'loading':
      return 'Loading WASM'
    case 'connecting':
      return 'Connecting'
    case 'connected':
      return 'Connected'
    case 'disconnected':
      return 'Disconnected'
    case 'error':
      return 'Error'
    default:
      return 'Ready'
  }
})

// Active IronRDP runtime handles
let ironElement = null
let userInteraction = null
let resizeObserver = null
let resizeTimer = null
let manualDisconnect = false

function parseDomainAndUser(rawUser, explicitDomain) {
  let username = (rawUser || '').trim()
  let domain = (explicitDomain || '').trim()
  if (!domain && username.includes('\\')) {
    const idx = username.indexOf('\\')
    domain = username.slice(0, idx)
    username = username.slice(idx + 1)
  }
  return { username, domain }
}

function formatIronError(err, rdpMod) {
  if (!err) return 'Unknown RDP connection error'
  if (typeof err === 'string') return err
  try {
    if (typeof err.kind === 'function') {
      const kind = err.kind()
      const details = typeof err.rdcleanpathDetails === 'function' ? err.rdcleanpathDetails() : undefined
      const codes = rdpMod?.RDCleanPathErrorCode || {}
      switch (kind) {
        case 1:
          return 'Authentication failed: wrong password.'
        case 2:
          return 'Logon failure: check username, password, or domain.'
        case 3:
          return 'Access denied by remote RDP server.'
        case 4: {
          if (details?.errorCode === codes.EXPIRED) return 'RDP proxy token expired. Please try connecting again.'
          if (details?.errorCode === codes.TARGET_UNREACHABLE) return `Target RDP server ${props.session.host}:${props.session.port || 3389} is unreachable.`
          if (details?.errorCode === codes.DNS_RESOLUTION_FAILED) return `Could not resolve hostname "${props.session.host}".`
          if (details?.errorCode === codes.TLS_HANDSHAKE_FAILED) return 'TLS handshake with the target RDP server failed.'
          return `RDCleanPath proxy error${details?.errorCode ? ` (code ${details.errorCode})` : ''}.`
        }
        case 5:
          return 'Failed to connect to Binôme RDCleanPath WebSocket proxy.'
        case 6:
          return 'RDP security negotiation failed (verify NLA / TLS settings on the server).'
        default:
          break
      }
      if (typeof err.backtrace === 'function') {
        const bt = err.backtrace()
        if (bt) return bt.split('\n')[0]
      }
    }
  } catch {
    // fall through
  }
  return err.message || String(err)
}

function teardownIronElement() {
  if (resizeTimer) {
    clearTimeout(resizeTimer)
    resizeTimer = null
  }
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
  if (userInteraction) {
    try {
      userInteraction.shutdown()
    } catch {
      // ignore shutdown errors
    }
    userInteraction = null
  }
  if (ironElement) {
    ironElement.remove()
    ironElement = null
  }
  remoteClipboardReady.value = false
}

function createIronElement(rdpMod) {
  return new Promise((resolve, reject) => {
    const host = canvasHostRef.value
    if (!host) {
      reject(new Error('Canvas container is not mounted'))
      return
    }
    host.innerHTML = ''

    const el = document.createElement('iron-remote-desktop')
    el.style.width = '100%'
    el.style.height = '100%'
    el.style.display = 'block'
    el.module = rdpMod.Backend
    el.scale = scaleMode.value
    el.flexcenter = 'true'
    el.verbose = 'false'

    const onReady = (evt) => {
      el.removeEventListener('ready', onReady)
      const ui = evt?.detail?.irgUserInteraction
      if (!ui) {
        reject(new Error('IronRDP web component did not expose UserInteraction'))
        return
      }
      resolve({ el, ui })
    }
    el.addEventListener('ready', onReady)
    host.appendChild(el)
    ironElement = el
  })
}

function startResizeObserver() {
  if (!canvasHostRef.value || typeof ResizeObserver === 'undefined') return
  resizeObserver = new ResizeObserver((entries) => {
    if (status.value !== 'connected' || !userInteraction) return
    const rect = entries[0]?.contentRect
    if (!rect || rect.width < 200 || rect.height < 200) return
    if (resizeTimer) clearTimeout(resizeTimer)
    resizeTimer = setTimeout(() => {
      if (status.value !== 'connected' || !userInteraction) return
      const w = Math.max(200, Math.floor(rect.width) & ~1)
      const h = Math.max(200, Math.floor(rect.height) & ~1)
      try {
        userInteraction.resize(w, h)
      } catch {
        // ignore if server does not support dynamic display control
      }
    }, 250)
  })
  resizeObserver.observe(canvasHostRef.value)
}

async function connectInBrowser() {
  if (!props.session?.id) {
    errorMessage.value = 'Save this RDP session first before connecting in the browser.'
    return
  }

  teardownIronElement()
  manualDisconnect = false
  errorMessage.value = ''
  warningMessage.value = ''
  status.value = 'loading'

  let rdpMod
  try {
    rdpMod = await loadIronRDP()
  } catch (err) {
    status.value = 'error'
    errorMessage.value = `Failed to load IronRDP WebAssembly module: ${err?.message || err}`
    return
  }

  if (manualDisconnect) {
    status.value = 'idle'
    return
  }

  status.value = 'connecting'

  try {
    // 1. Obtain single-use RDCleanPath proxy token bound to this saved session.
    const tokRes = await fetch(`/api/rdp/${encodeURIComponent(props.session.id)}/token`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' }
    })
    if (!tokRes.ok) {
      let msg = `Failed to authorize RDP session (HTTP ${tokRes.status})`
      try {
        const body = await tokRes.json()
        if (body?.error) msg = body.error
      } catch {
        // ignore
      }
      throw new Error(msg)
    }
    const tokData = await tokRes.json()

    // Determine effective credentials (never logged).
    const rawUser = showCredentialForm.value ? credUsername.value : (tokData.username || credUsername.value)
    const password = showCredentialForm.value ? credPassword.value : (tokData.password || credPassword.value)

    if (!password) {
      showCredentialForm.value = true
      status.value = 'idle'
      errorMessage.value = 'Please enter credentials to connect to this RDP server.'
      return
    }

    const { username, domain } = parseDomainAndUser(rawUser, credDomain.value)

    // 2. Mount <iron-remote-desktop> web component and await ready event.
    const { ui } = await createIronElement(rdpMod)
    userInteraction = ui

    ui.setEnableClipboard(clipboardEnabled.value)
    ui.setEnableAutoClipboard(clipboardEnabled.value)
    ui.onWarningCallback((msg) => {
      warningMessage.value = msg
    })
    ui.onClipboardRemoteUpdateCallback(() => {
      remoteClipboardReady.value = true
    })

    // 3. Build IronRDP Config pointing at Binôme's RDCleanPath WebSocket proxy.
    const wsProto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const proxyAddress = `${wsProto}//${window.location.host}/ws/rdp/${encodeURIComponent(props.session.id)}`
    const destination = `${tokData.host || props.session.host}:${tokData.port || props.session.port || 3389}`

    const rect = canvasHostRef.value?.getBoundingClientRect()
    const initW = Math.max(640, Math.floor((rect?.width || 1280)) & ~1)
    const initH = Math.max(480, Math.floor((rect?.height || 720)) & ~1)

    const builder = ui
      .configBuilder()
      .withUsername(username)
      .withPassword(password)
      .withDestination(destination)
      .withProxyAddress(proxyAddress)
      .withAuthToken(tokData.token)
      .withDesktopSize({ width: initW, height: initH })
      .withExtension(rdpMod.displayControl(true))
      .withExtension(rdpMod.enableServerPointer(true))
      .withExtension(rdpMod.clientName('Binome'))

    if (domain) {
      builder.withServerDomain(domain)
    }

    const config = builder.build()

    // 4. Establish RDCleanPath + CredSSP/NLA + RDP session.
    const sessionInfo = await ui.connect(config)

    if (manualDisconnect) {
      teardownIronElement()
      status.value = 'disconnected'
      return
    }

    ui.setVisibility(true)
    applyScaleMode()
    status.value = 'connected'
    startResizeObserver()

    // 5. Run the RDP event loop until termination.
    sessionInfo
      .run()
      .then((termInfo) => {
        if (!manualDisconnect) {
          const reason = typeof termInfo?.reason === 'function' ? termInfo.reason() : ''
          if (reason && !reason.toLowerCase().includes('normal')) {
            warningMessage.value = `Session ended: ${reason}`
          }
        }
        teardownIronElement()
        status.value = 'disconnected'
      })
      .catch((runErr) => {
        if (!manualDisconnect) {
          errorMessage.value = formatIronError(runErr, rdpMod)
          status.value = 'error'
        } else {
          status.value = 'disconnected'
        }
        teardownIronElement()
      })
  } catch (err) {
    teardownIronElement()
    if (manualDisconnect) {
      status.value = 'disconnected'
      return
    }
    status.value = 'error'
    errorMessage.value = formatIronError(err, rdpMod)
    // If authentication failed, reveal credential form so the user can retry.
    if (typeof err?.kind === 'function' && (err.kind() === 1 || err.kind() === 2)) {
      showCredentialForm.value = true
    }
  }
}

function disconnect() {
  manualDisconnect = true
  teardownIronElement()
  status.value = 'disconnected'
}

function applyScaleMode() {
  if (!userInteraction) return
  const map = { fit: 1, full: 2, real: 3 }
  try {
    userInteraction.setScale(map[scaleMode.value] || 1)
  } catch {
    // ignore
  }
}

function sendCtrlAltDel() {
  if (!userInteraction) return
  try {
    userInteraction.ctrlAltDel()
  } catch {
    // ignore
  }
}

function toggleClipboard() {
  clipboardEnabled.value = !clipboardEnabled.value
  if (userInteraction) {
    try {
      userInteraction.setEnableClipboard(clipboardEnabled.value)
      userInteraction.setEnableAutoClipboard(clipboardEnabled.value)
    } catch {
      // ignore
    }
  }
}

async function copyRemoteClipboard() {
  if (!userInteraction) return
  try {
    await userInteraction.saveRemoteClipboardData()
    remoteClipboardReady.value = false
  } catch (err) {
    warningMessage.value = `Clipboard copy failed: ${err?.message || err}`
  }
}

function toggleFullscreen() {
  if (!rootRef.value) return
  if (document.fullscreenElement) {
    document.exitFullscreen().catch(() => {})
  } else {
    rootRef.value.requestFullscreen().catch(() => {})
  }
}

function handleFullscreenChange() {
  isFullscreen.value = Boolean(document.fullscreenElement)
}

function downloadRdpFile() {
  const content = [
    `full address:s:${props.session.host}:${props.session.port || 3389}`,
    `username:s:${props.session.username || ''}`,
    'screen mode id:i:2',
    'use multimon:i:0',
    'session bpp:i:32',
    'compression:i:1',
    'keyboardhook:i:2',
    'audiomode:i:0',
    'redirectclipboard:i:1',
    'redirectprinters:i:0',
    'redirectcomports:i:0',
    'redirectsmartcards:i:0',
    'displayconnectionbar:i:1'
  ].join('\r\n')

  const blob = new Blob([content], { type: 'application/x-rdp' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${props.session.name.replace(/[^a-zA-Z0-9_-]/g, '_')}.rdp`
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}

onMounted(() => {
  document.addEventListener('fullscreenchange', handleFullscreenChange)
})

onUnmounted(() => {
  document.removeEventListener('fullscreenchange', handleFullscreenChange)
  manualDisconnect = true
  teardownIronElement()
})
</script>
