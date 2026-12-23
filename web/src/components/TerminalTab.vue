<template>
  <div class="relative w-full h-full bg-[#161920] overflow-hidden flex flex-col">
    <!-- Connecting / Disconnected Banner -->
    <div 
      v-if="status !== 'connected' && !promptMode" 
      class="absolute top-2 right-4 z-20 px-3 py-1 rounded text-xs flex items-center gap-2 shadow-lg backdrop-blur"
      :class="status === 'connecting' ? 'bg-blue-900/80 text-blue-200 border border-blue-700/50' : 'bg-red-900/80 text-red-200 border border-red-700/50'"
    >
      <span v-if="status === 'connecting'" class="w-2 h-2 rounded-full bg-blue-400 animate-ping"></span>
      <span v-else class="w-2 h-2 rounded-full bg-red-400"></span>
      <span>{{ status === 'connecting' ? 'Connecting SSH PTY...' : (errorMessage || 'Disconnected') }}</span>
      <button 
        v-if="status === 'disconnected'" 
        @click="reconnect" 
        class="ml-2 px-2 py-0.5 bg-red-800 hover:bg-red-700 rounded text-[10px] uppercase font-bold"
      >
        Retry
      </button>
    </div>

    <!-- Credential prompt (Quick Connect, ssh-style) -->
    <div 
      v-if="promptMode" 
      class="absolute top-2 right-4 z-20 px-3 py-2 rounded text-sm flex items-center gap-2 shadow-lg backdrop-blur bg-[#0d1117]/90 border border-[#3b4252]"
    >
      <span class="text-gray-300 font-mono shrink-0">{{ promptLabel }}</span>
      <input 
        type="text" 
        ref="promptInput" 
        @keydown.enter="submitPrompt" 
        class="w-56 rounded px-2 py-1 bg-[#0d1117] text-gray-100 border border-[#3b4252] font-mono text-sm outline-none" 
      />
    </div>

    <!-- Terminal Container -->
    <div 
      ref="terminalContainer" 
      @click="focusTerminal"
      class="flex-1 w-full h-full p-2 select-text overflow-hidden cursor-text"
    ></div>

    <!-- Mobile Terminal Accessory Bar -->
    <div 
      v-if="isMobile && showAccessoryBar" 
      class="h-9 bg-[#14171f] border-t border-[#2e3440] flex items-center px-1.5 gap-1 shrink-0 select-none overflow-x-auto scrollbar-none z-20 shadow-md"
    >
      <button 
        type="button" 
        @mousedown.prevent="sendKey('\x1b')" 
        class="px-2.5 py-1 text-xs font-mono font-bold bg-[#282d37] active:bg-blue-600 active:text-white text-gray-200 rounded border border-[#3b4252] shrink-0"
        title="Escape"
      >
        ESC
      </button>
      <button 
        type="button" 
        @mousedown.prevent="sendKey('\t')" 
        class="px-2.5 py-1 text-xs font-mono font-bold bg-[#282d37] active:bg-blue-600 active:text-white text-gray-200 rounded border border-[#3b4252] shrink-0"
        title="Tab Autocomplete"
      >
        TAB
      </button>
      <button 
        type="button" 
        @mousedown.prevent="toggleCtrl" 
        :class="ctrlActive ? 'bg-red-600 text-white border-red-500' : 'bg-[#282d37] text-gray-200 border-[#3b4252]'"
        class="px-2 py-1 text-xs font-mono font-bold rounded border shrink-0 transition"
        title="Ctrl modifier"
      >
        CTRL
      </button>
      <button 
        type="button" 
        @mousedown.prevent="toggleAlt" 
        :class="altActive ? 'bg-purple-600 text-white border-purple-500' : 'bg-[#282d37] text-gray-200 border-[#3b4252]'"
        class="px-2 py-1 text-xs font-mono font-bold rounded border shrink-0 transition"
        title="Alt modifier"
      >
        ALT
      </button>

      <div class="h-4 w-[1px] bg-[#2e3440] mx-0.5 shrink-0"></div>

      <!-- Arrow Keys -->
      <button 
        type="button" 
        @mousedown.prevent="sendKey('\x1b[A')" 
        class="px-2 py-1 text-xs font-mono bg-[#282d37] active:bg-blue-600 text-gray-200 rounded border border-[#3b4252] shrink-0" 
        title="Up Arrow"
      >
        ↑
      </button>
      <button 
        type="button" 
        @mousedown.prevent="sendKey('\x1b[B')" 
        class="px-2 py-1 text-xs font-mono bg-[#282d37] active:bg-blue-600 text-gray-200 rounded border border-[#3b4252] shrink-0" 
        title="Down Arrow"
      >
        ↓
      </button>
      <button 
        type="button" 
        @mousedown.prevent="sendKey('\x1b[D')" 
        class="px-2 py-1 text-xs font-mono bg-[#282d37] active:bg-blue-600 text-gray-200 rounded border border-[#3b4252] shrink-0" 
        title="Left Arrow"
      >
        ←
      </button>
      <button 
        type="button" 
        @mousedown.prevent="sendKey('\x1b[C')" 
        class="px-2 py-1 text-xs font-mono bg-[#282d37] active:bg-blue-600 text-gray-200 rounded border border-[#3b4252] shrink-0" 
        title="Right Arrow"
      >
        →
      </button>

      <div class="h-4 w-[1px] bg-[#2e3440] mx-0.5 shrink-0"></div>

      <!-- CLI Symbols -->
      <button 
        type="button" 
        @mousedown.prevent="sendKey('|')" 
        class="px-2 py-1 text-xs font-mono bg-[#282d37] active:bg-blue-600 text-gray-300 rounded border border-[#3b4252] shrink-0"
        title="Pipe"
      >
        |
      </button>
      <button 
        type="button" 
        @mousedown.prevent="sendKey('~')" 
        class="px-2 py-1 text-xs font-mono bg-[#282d37] active:bg-blue-600 text-gray-300 rounded border border-[#3b4252] shrink-0"
        title="Tilde / Home"
      >
        ~
      </button>
      <button 
        type="button" 
        @mousedown.prevent="sendKey('/')" 
        class="px-2 py-1 text-xs font-mono bg-[#282d37] active:bg-blue-600 text-gray-300 rounded border border-[#3b4252] shrink-0"
        title="Slash"
      >
        /
      </button>
      <button 
        type="button" 
        @mousedown.prevent="sendKey('-')" 
        class="px-2 py-1 text-xs font-mono bg-[#282d37] active:bg-blue-600 text-gray-300 rounded border border-[#3b4252] shrink-0"
        title="Dash"
      >
        -
      </button>

      <!-- Dedicated Quick Cancel ^C button -->
      <button 
        type="button" 
        @mousedown.prevent="sendKey('\x03')" 
        class="px-2 py-1 text-xs font-mono font-bold bg-rose-950/70 active:bg-rose-600 text-rose-300 rounded border border-rose-700/50 shrink-0"
        title="Cancel command (Ctrl+C)"
      >
        ^C
      </button>
    </div>
  </div>
</template>

<script setup>
import { ref, onMounted, onBeforeUnmount, watch } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebLinksAddon } from '@xterm/addon-web-links'

const props = defineProps({
  session: {
    type: Object,
    required: true
  },
  active: {
    type: Boolean,
    default: true
  },
  multiExec: {
    type: Boolean,
    default: false
  },
  isMobile: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits([
  'init-connection',
  'cwd-changed',
  'telemetry-update',
  'broadcast-input'
])

const terminalContainer = ref(null)
const status = ref('connecting') // 'connecting', 'connected', 'disconnected', 'prompt'
const errorMessage = ref('')
const promptMode = ref('')
const promptLabel = ref('')
const promptInput = ref(null)
let quickUser = ''
let quickPass = ''
let authFails = 0

let term = null
let fitAddon = null
let socket = null
let resizeObserver = null
const encoder = new TextEncoder()

onMounted(() => {
  initTerminal()
  connectWebSocket()
})

onBeforeUnmount(() => {
  cleanup()
})

// Auto refit when tab becomes active
watch(() => props.active, (isActive) => {
  if (isActive && fitAddon && term) {
    setTimeout(() => {
      fitAddon.fit()
      term.focus()
    }, 50)
  }
})

function initTerminal() {
  term = new Terminal({
    cursorBlink: true,
    cursorStyle: 'block',
    fontSize: 14,
    fontFamily: '"JetBrains Mono", "Cascadia Code", "Fira Code", Consolas, "Courier New", monospace',
    lineHeight: 1.2,
    theme: {
      background: '#161920',
      foreground: '#e5e9f0',
      cursor: '#3b82f6',
      cursorAccent: '#161920',
      selectionBackground: '#3b4252',
      black: '#3b4252',
      red: '#bf616a',
      green: '#a3be8c',
      yellow: '#ebcb8b',
      blue: '#81a1c1',
      magenta: '#b48ead',
      cyan: '#88c0d0',
      white: '#e5e9f0',
      brightBlack: '#4c566a',
      brightRed: '#d08770',
      brightGreen: '#a3be8c',
      brightYellow: '#ebcb8b',
      brightBlue: '#81a1c1',
      brightMagenta: '#b48ead',
      brightCyan: '#8fbcbb',
      brightWhite: '#eceff4'
    },
    allowProposedApi: true
  })

  fitAddon = new FitAddon()
  term.loadAddon(fitAddon)
  term.loadAddon(new WebLinksAddon())

  term.open(terminalContainer.value)
  fitAddon.fit()

// Mobile accessory bar state & handlers
const showAccessoryBar = ref(true)
const ctrlActive = ref(false)
const altActive = ref(false)

function toggleCtrl() {
  ctrlActive.value = !ctrlActive.value
}

function toggleAlt() {
  altActive.value = !altActive.value
}

function sendKey(data) {
  if (socket && socket.readyState === WebSocket.OPEN) {
    socket.send(encoder.encode(data))
  }
  if (props.multiExec) {
    emit('broadcast-input', data)
  }
  if (term) {
    term.focus()
  }
}

function focusTerminal() {
  if (term) {
    term.focus()
  }
}

  // Handle keystrokes
  term.onData((data) => {
    let out = data
    if (ctrlActive.value) {
      if (out.length === 1) {
        const code = out.charCodeAt(0)
        if ((code >= 65 && code <= 90) || (code >= 97 && code <= 122)) {
          out = String.fromCharCode(code % 32)
        }
      }
      ctrlActive.value = false
    } else if (altActive.value) {
      out = '\x1b' + out
      altActive.value = false
    }

    if (socket && socket.readyState === WebSocket.OPEN) {
      socket.send(encoder.encode(out))
    }
    // If multi-exec is on and this tab has focus, notify parent to broadcast
    if (props.multiExec) {
      emit('broadcast-input', out)
    }
  })

  // Resize observer
  resizeObserver = new ResizeObserver(() => {
    if (fitAddon && term && props.active) {
      fitAddon.fit()
      notifyResize()
    }
  })
  resizeObserver.observe(terminalContainer.value)
}

function notifyResize() {
  if (term && socket && socket.readyState === WebSocket.OPEN) {
    const cols = term.cols
    const rows = term.rows
    socket.send(JSON.stringify({
      type: 'resize',
      cols,
      rows
    }))
  }
}

function connectWebSocket() {
  status.value = 'connecting'
  errorMessage.value = ''

  const user = quickUser || props.session.username
  if (!user) {
    promptMode.value = 'user'
    promptLabel.value = `Username for ${props.session.host}:${props.session.port || 22}:`
    promptClearInput()
    status.value = 'prompt'
    return
  }

  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  let url = `${protocol}//${window.location.host}/ws/terminal?`

  if (props.session.id) {
    url += `session_id=${encodeURIComponent(props.session.id)}`
  } else {
    url += `host=${encodeURIComponent(props.session.host)}&port=${props.session.port || 22}&user=${encodeURIComponent(user)}`
    const pass = props.session.password || quickPass
    if (pass) {
      url += `&password=${encodeURIComponent(pass)}`
    }
  }

  if (term) {
    url += `&cols=${term.cols || 120}&rows=${term.rows || 35}`
  }

  socket = new WebSocket(url)
  socket.binaryType = 'arraybuffer'

  socket.onopen = () => {
    status.value = 'connected'
    notifyResize()
    if (props.active && term) {
      term.focus()
    }
  }

  socket.onmessage = (event) => {
    if (event.data instanceof ArrayBuffer) {
      // Raw terminal output bytes from SSH stdout
      term.write(new Uint8Array(event.data))
    } else if (typeof event.data === 'string') {
      try {
        const msg = JSON.parse(event.data)
        if (msg.type === 'init') {
          emit('init-connection', {
            connId: msg.conn_id,
            cwd: msg.cwd,
            session: msg.session
          })
        } else if (msg.type === 'cwd') {
          emit('cwd-changed', msg.path)
        } else if (msg.type === 'telemetry') {
          emit('telemetry-update', msg.data)
        } else if (msg.type === 'error') {
          errorMessage.value = msg.error
          if (msg.error.includes('unable to authenticate') && authFails < 2) {
            authFails++
            status.value = 'prompt'
            promptMode.value = 'password'
            const u = quickUser || props.session.username
            promptLabel.value = `${u}@${props.session.host}:${props.session.port || 22} password:`
            promptClearInput()
            return
          }
          status.value = 'disconnected'
        }
      } catch (e) {
        term.write(event.data)
      }
    }
  }

  socket.onerror = () => {
    status.value = 'disconnected'
    errorMessage.value = 'WebSocket connection error'
  }

  socket.onclose = () => {
    status.value = 'disconnected'
  }
}

// Receive broadcast input from external tabs
function injectInput(data) {
  if (socket && socket.readyState === WebSocket.OPEN) {
    socket.send(encoder.encode(data))
  }
}

function reconnect() {
  cleanupSocket()
  connectWebSocket()
}

function promptClearInput() {
  if (promptInput.value) {
    promptInput.value.value = ''
  }
}

function submitPrompt() {
  const mode = promptMode.value
  const value = promptInput.value ? promptInput.value.value : ''
  promptClearInput()
  if (!value) return
  if (mode === 'user') {
    quickUser = value
  } else {
    quickPass = value
    authFails = 0
  }
  promptMode.value = ''
  connectWebSocket()
}

function cleanupSocket() {
  if (socket) {
    socket.onopen = null
    socket.onmessage = null
    socket.onerror = null
    socket.onclose = null
    if (socket.readyState === WebSocket.OPEN) {
      socket.close()
    }
    socket = null
  }
}

function cleanup() {
  cleanupSocket()
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
  if (term) {
    term.dispose()
    term = null
  }
}

defineExpose({
  injectInput,
  reconnect,
  status,
  focus: () => term && term.focus()
})
</script>
