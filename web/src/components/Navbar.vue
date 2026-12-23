<template>
  <header class="h-12 bg-[#1a1d24] border-b border-[#2e3440] flex items-center justify-between px-2 sm:px-3 shrink-0 select-none relative z-40">
    <!-- Left: Sidebar Toggle, Brand & Main Actions -->
    <div class="relative z-10 flex items-center gap-1.5 sm:gap-2.5 min-w-0">
      <!-- Sidebar Toggle (Mobile & Desktop) -->
      <button 
        @click="$emit('toggle-sidebar')" 
        :class="showSidebar ? 'bg-blue-600/20 text-blue-400 border border-blue-500/40' : 'text-gray-400 hover:text-white hover:bg-[#282d37]'"
        class="p-1.5 rounded transition shrink-0"
        title="Toggle Sessions Sidebar"
      >
        <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 6h16M4 12h16M4 18h7"/>
        </svg>
      </button>

      <!-- Brand -->
      <div class="flex items-center gap-1.5 font-bold text-white tracking-wide shrink-0">
        <div class="w-7 h-7 rounded bg-gradient-to-tr from-blue-600 to-indigo-500 flex items-center justify-center shadow shrink-0">
          <svg class="w-4 h-4 text-white" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 9l3 3-3 3m5 0h3M5 20h14a2 2 0 002-2V6a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z"/>
          </svg>
        </div>
        <span class="text-sm sm:text-base font-semibold bg-gradient-to-r from-blue-400 to-indigo-300 bg-clip-text text-transparent">Binôme</span>
        <span class="text-[9px] uppercase font-bold tracking-wider px-1 py-0.5 rounded bg-blue-900/40 text-blue-400 border border-blue-700/50 hidden sm:inline">Native</span>
      </div>

      <div class="h-4 w-[1px] bg-[#2e3440] mx-0.5 hidden sm:block shrink-0"></div>

      <!-- Action Buttons -->
      <button 
        @click="$emit('open-session-modal')" 
        class="flex items-center gap-1 px-2 sm:px-2.5 py-1 text-xs font-medium bg-blue-600 hover:bg-blue-500 text-white rounded transition shadow-sm shrink-0"
        title="Create new SSH or RDP session"
      >
        <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/>
        </svg>
        <span class="hidden sm:inline">Session</span>
      </button>

      <!-- Desktop-only Actions (Large screens) -->
      <div class="hidden lg:flex items-center gap-1.5 shrink-0">
        <button 
          @click="$emit('open-import-modal')" 
          class="flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium bg-[#282d37] hover:bg-[#343b49] text-gray-200 rounded border border-[#3b4252] transition"
          title="Import OpenSSH config (~/.ssh/config) or MobaXterm.ini bookmarks"
        >
          <svg class="w-3.5 h-3.5 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"/>
          </svg>
          <span>Import Config</span>
        </button>

        <button 
          @click="$emit('open-export-modal')" 
          class="flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium bg-[#282d37] hover:bg-[#343b49] text-gray-200 rounded border border-[#3b4252] transition"
          title="Export sessions to OpenSSH config, MobaXterm .mxtsessions, or JSON backup"
        >
          <svg class="w-3.5 h-3.5 text-indigo-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m4-4l-4 4m0 0l-4-4m4 4V4"/>
          </svg>
          <span>Export Config</span>
        </button>

        <button 
          @click="$emit('toggle-multiexec')"
          :class="multiExec ? 'bg-red-600 hover:bg-red-500 text-white animate-pulse shadow-red-900/50' : 'bg-[#282d37] hover:bg-[#343b49] text-gray-300 border border-[#3b4252]'"
          class="flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded transition shadow-sm"
          title="Send keyboard input simultaneously to all active terminals"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 17V7m0 10a2 2 0 01-2 2H5a2 2 0 01-2-2V7a2 2 0 012-2h2a2 2 0 012 2m0 10a2 2 0 002 2h2a2 2 0 002-2M9 7a2 2 0 012-2h2a2 2 0 012 2m0 10V7m0 10a2 2 0 002 2h2a2 2 0 002-2V7a2 2 0 00-2-2h-2a2 2 0 00-2 2"/>
          </svg>
          <span>Multi-Exec</span>
          <span v-if="multiExec" class="text-[9px] uppercase font-bold tracking-wider px-1 bg-black/40 rounded">Active</span>
        </button>

        <button 
          @click="$emit('open-mcp-modal')" 
          class="flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium bg-emerald-950/60 hover:bg-emerald-900/70 text-emerald-300 rounded border border-emerald-700/50 transition"
          title="Open SSH MCP & AI Agent Gateway Configuration and Audit Log"
        >
          <svg class="w-3.5 h-3.5 text-emerald-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13 10V3L4 14h7v7l9-11h-7z"/>
          </svg>
          <span>MCP / AI</span>
        </button>
      </div>

      <!-- Mobile / Tablet Overflow Menu (screens < 1024px) -->
      <div class="lg:hidden relative" ref="overflowMenuRef">
        <button 
          @click="showOverflowMenu = !showOverflowMenu" 
          class="p-1.5 bg-[#282d37] hover:bg-[#343b49] text-gray-300 hover:text-white rounded border border-[#3b4252] transition flex items-center justify-center"
          title="More tools"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 12h.01M12 12h.01M19 12h.01M6 12a1 1 0 11-2 0 1 1 0 012 0zm7 0a1 1 0 11-2 0 1 1 0 012 0zm7 0a1 1 0 11-2 0 1 1 0 012 0z"/>
          </svg>
        </button>

        <!-- Dropdown Menu -->
        <div 
          v-if="showOverflowMenu" 
          class="absolute left-0 mt-1.5 w-48 bg-[#1a1d24] border border-[#2e3440] rounded-lg shadow-2xl py-1 text-xs z-50 divide-y divide-[#282d37]"
        >
          <button 
            @click="$emit('open-import-modal'); showOverflowMenu = false"
            class="w-full px-3 py-2 text-left flex items-center gap-2 text-gray-200 hover:bg-[#202530] transition"
          >
            <svg class="w-3.5 h-3.5 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"/>
            </svg>
            <span>Import Config</span>
          </button>

          <button 
            @click="$emit('open-export-modal'); showOverflowMenu = false"
            class="w-full px-3 py-2 text-left flex items-center gap-2 text-gray-200 hover:bg-[#202530] transition"
          >
            <svg class="w-3.5 h-3.5 text-indigo-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m4-4l-4 4m0 0l-4-4m4 4V4"/>
            </svg>
            <span>Export Config</span>
          </button>

          <button 
            @click="$emit('toggle-multiexec'); showOverflowMenu = false"
            class="w-full px-3 py-2 text-left flex items-center justify-between text-gray-200 hover:bg-[#202530] transition"
          >
            <span class="flex items-center gap-2">
              <svg class="w-3.5 h-3.5 text-red-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 17V7m0 10a2 2 0 01-2 2H5a2 2 0 01-2-2V7a2 2 0 012-2h2a2 2 0 012 2m0 10a2 2 0 002 2h2a2 2 0 002-2M9 7a2 2 0 012-2h2a2 2 0 012 2m0 10V7m0 10a2 2 0 002 2h2a2 2 0 002-2V7a2 2 0 00-2-2h-2a2 2 0 00-2 2"/>
              </svg>
              <span>Multi-Exec</span>
            </span>
            <span v-if="multiExec" class="text-[9px] bg-red-600 text-white px-1.5 py-0.5 rounded font-bold uppercase">ON</span>
          </button>

          <button 
            @click="$emit('open-mcp-modal'); showOverflowMenu = false"
            class="w-full px-3 py-2 text-left flex items-center gap-2 text-emerald-400 hover:bg-[#202530] transition"
          >
            <svg class="w-3.5 h-3.5 text-emerald-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13 10V3L4 14h7v7l9-11h-7z"/>
            </svg>
            <span>MCP / AI Agent</span>
          </button>
        </div>
      </div>
    </div>

    <!-- Center: Desktop Quick Connect Bar (screens >= 768px) -->
    <div class="hidden md:flex items-center gap-2 max-w-md w-full mx-3">
      <div class="flex items-center flex-1 bg-[#12141a] border border-[#2e3440] rounded px-2.5 py-1 text-xs focus-within:border-blue-500">
        <svg class="w-3.5 h-3.5 text-gray-400 mr-2 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13 10V3L4 14h7v7l9-11h-7z"/>
        </svg>
        <input 
          v-model="quickHost" 
          @keyup.enter="handleQuickConnect"
          placeholder="Quick connect: [user@]hostname[:port]" 
          class="bg-transparent border-none outline-none text-gray-200 placeholder-gray-500 w-full text-xs"
        />
      </div>
      <button 
        @click="handleQuickConnect"
        class="px-2.5 py-1 text-xs font-medium bg-[#2e3440] hover:bg-blue-600 text-gray-200 hover:text-white rounded transition shrink-0"
      >
        Connect
      </button>
    </div>

    <!-- Right: Mobile Search Toggle, Split Screen (Desktop), & SFTP Toggle -->
    <div class="flex items-center gap-1.5 sm:gap-2 shrink-0">
      <!-- Mobile Quick Connect Toggle Button (screens < 768px) -->
      <button 
        @click="showMobileQuickConnect = !showMobileQuickConnect"
        :class="showMobileQuickConnect ? 'bg-blue-600 text-white' : 'bg-[#282d37] text-gray-300 hover:text-white'"
        class="md:hidden p-1.5 rounded border border-[#3b4252] transition flex items-center justify-center"
        title="Quick Connect"
      >
        <svg class="w-3.5 h-3.5 text-amber-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13 10V3L4 14h7v7l9-11h-7z"/>
        </svg>
      </button>

      <!-- Split View Controls (Desktop only, >= 768px) -->
      <div class="hidden md:flex items-center bg-[#12141a] rounded p-0.5 border border-[#2e3440]">
        <button 
          @click="$emit('set-layout', 'single')" 
          :class="layout === 'single' ? 'bg-[#2e3440] text-blue-400' : 'text-gray-400 hover:text-gray-200'"
          class="p-1 rounded transition" 
          title="Single Terminal"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <rect x="3" y="3" width="18" height="18" rx="2" stroke-width="2"/>
          </svg>
        </button>
        <button 
          @click="$emit('set-layout', 'split-v')" 
          :class="layout === 'split-v' ? 'bg-[#2e3440] text-blue-400' : 'text-gray-400 hover:text-gray-200'"
          class="p-1 rounded transition" 
          title="Split Vertically (2 Terminals Side-by-Side)"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <rect x="3" y="3" width="18" height="18" rx="2" stroke-width="2"/>
            <path stroke-width="2" d="M12 3v18"/>
          </svg>
        </button>
        <button 
          @click="$emit('set-layout', 'split-h')" 
          :class="layout === 'split-h' ? 'bg-[#2e3440] text-blue-400' : 'text-gray-400 hover:text-gray-200'"
          class="p-1 rounded transition" 
          title="Split Horizontally (2 Terminals Top-Bottom)"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <rect x="3" y="3" width="18" height="18" rx="2" stroke-width="2"/>
            <path stroke-width="2" d="M3 12h18"/>
          </svg>
        </button>
        <button 
          @click="$emit('set-layout', 'quad')" 
          :class="layout === 'quad' ? 'bg-[#2e3440] text-blue-400' : 'text-gray-400 hover:text-gray-200'"
          class="p-1 rounded transition" 
          title="Quad Grid (4 Terminals)"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <rect x="3" y="3" width="18" height="18" rx="2" stroke-width="2"/>
            <path stroke-width="2" d="M12 3v18M3 12h18"/>
          </svg>
        </button>
      </div>

      <div class="h-4 w-[1px] bg-[#2e3440] mx-0.5 hidden md:block"></div>

      <!-- SFTP Toggle (Always pinned and visible) -->
      <button 
        @click="$emit('toggle-sftp')" 
        :class="showSftp ? 'bg-blue-600/30 text-blue-300 border-blue-500/50' : 'bg-[#282d37] text-gray-300 border-[#3b4252]'"
        class="flex items-center gap-1 sm:gap-1.5 px-2 sm:px-2.5 py-1 text-xs font-medium rounded border transition shrink-0"
        title="Toggle SFTP file browser panel"
      >
        <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 7v10a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-6l-2-2H5a2 2 0 00-2 2z"/>
        </svg>
        <span class="hidden sm:inline">SFTP</span>
      </button>
    </div>

    <!-- Mobile Quick Connect Slide-Down Bar -->
    <div 
      v-if="showMobileQuickConnect" 
      class="md:hidden absolute top-12 left-0 right-0 bg-[#161920] border-b border-[#2e3440] p-2.5 flex items-center gap-2 z-50 shadow-2xl animate-in slide-in-from-top-2 duration-150"
    >
      <div class="flex items-center flex-1 bg-[#12141a] border border-[#2e3440] rounded px-2.5 py-1.5 text-xs focus-within:border-blue-500">
        <svg class="w-3.5 h-3.5 text-gray-400 mr-2 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13 10V3L4 14h7v7l9-11h-7z"/>
        </svg>
        <input 
          v-model="quickHost" 
          @keyup.enter="handleMobileQuickConnect"
          placeholder="[user@]hostname[:port]" 
          class="bg-transparent border-none outline-none text-gray-200 placeholder-gray-500 w-full text-xs"
          autofocus
        />
      </div>
      <button 
        @click="handleMobileQuickConnect"
        class="px-3 py-1.5 text-xs font-semibold bg-blue-600 hover:bg-blue-500 text-white rounded shadow transition shrink-0"
      >
        Connect
      </button>
      <button 
        @click="showMobileQuickConnect = false"
        class="p-1.5 text-gray-400 hover:text-white rounded"
      >
        <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
        </svg>
      </button>
    </div>
  </header>
</template>

<script setup>
import { ref, onMounted, onUnmounted } from 'vue'

const props = defineProps({
  multiExec: Boolean,
  showSftp: Boolean,
  showSidebar: Boolean,
  layout: {
    type: String,
    default: 'single'
  }
})

const emit = defineEmits([
  'open-session-modal',
  'open-import-modal',
  'open-export-modal',
  'open-mcp-modal',
  'toggle-multiexec',
  'quick-connect',
  'set-layout',
  'toggle-sftp',
  'toggle-sidebar'
])

const quickHost = ref('')
const showOverflowMenu = ref(false)
const showMobileQuickConnect = ref(false)
const overflowMenuRef = ref(null)

function handleQuickConnect() {
  if (!quickHost.value.trim()) return
  emit('quick-connect', quickHost.value.trim())
  quickHost.value = ''
}

function handleMobileQuickConnect() {
  if (!quickHost.value.trim()) return
  emit('quick-connect', quickHost.value.trim())
  quickHost.value = ''
  showMobileQuickConnect.value = false
}

function handleClickOutside(event) {
  if (overflowMenuRef.value && !overflowMenuRef.value.contains(event.target)) {
    showOverflowMenu.value = false
  }
}

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
})

onUnmounted(() => {
  document.removeEventListener('click', handleClickOutside)
})
</script>
