<template>
  <div 
    class="relative bg-[#1a1d24] border-l border-[#2e3440] flex flex-col shrink-0 select-none overflow-hidden h-full"
    :style="{ width: isMobile ? '100%' : (drawerWidth + 'px') }"
  >
    <!-- Left Resize Handle Splitter Strip (desktop only) -->
    <div 
      class="hidden md:block absolute left-0 top-0 bottom-0 w-1.5 cursor-ew-resize hover:bg-blue-500/80 active:bg-blue-500 transition-colors z-20 group"
      :class="{ 'bg-blue-500': isResizing }"
      @mousedown="startResize"
      title="Drag left/right to resize SFTP Browser"
    >
      <div class="h-8 w-1 bg-gray-500/40 rounded-full mx-auto my-auto absolute top-1/2 -translate-y-1/2 left-0.5 group-hover:bg-blue-400"></div>
    </div>

    <!-- Dragging transparent overlay to prevent event capture on canvas/iframes -->
    <div v-if="isResizing" class="fixed inset-0 z-50 cursor-ew-resize select-none"></div>

    <!-- SFTP Header -->
    <div class="p-2.5 border-b border-[#2e3440] space-y-2">
      <div class="flex items-center justify-between">
        <div class="flex items-center gap-1.5">
          <svg class="w-4 h-4 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 7v10a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-6l-2-2H5a2 2 0 00-2 2z"/>
          </svg>
          <span class="text-xs font-bold uppercase tracking-wider text-gray-300">SFTP Browser</span>
        </div>

        <div class="flex items-center gap-2">
          <!-- Follow Terminal Path Toggle & Status -->
          <div class="flex items-center gap-1.5">
            <span 
              v-if="restrictedPath" 
              class="text-[9px] text-amber-300 bg-amber-950/80 px-1 py-0.5 rounded border border-amber-600/40 font-mono tracking-tight" 
              title="Terminal is in a restricted folder. Follow Path is holding on last accessible directory."
            >
              Paused (Restricted)
            </span>
            <label class="flex items-center gap-1 text-[11px] text-gray-400 cursor-pointer hidden sm:flex" title="Auto-synchronize SFTP directory when shell path changes (OSC 7)">
              <input type="checkbox" v-model="followTerminal" class="rounded bg-[#12141a] border-[#2e3440] text-blue-500 focus:ring-0">
              <span :class="followTerminal ? 'text-blue-400 font-semibold' : 'text-gray-500'">Follow</span>
            </label>
          </div>

          <!-- Explicit Close Button -->
          <button 
            @click="$emit('close')" 
            class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-white rounded transition"
            title="Close SFTP Browser"
          >
            <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
            </svg>
          </button>
        </div>
      </div>

      <!-- Path Breadcrumbs & Nav Buttons -->
      <div class="flex items-center gap-1 bg-[#12141a] border border-[#2e3440] rounded px-1.5 py-1 text-xs">
        <button @click="navigateUp" class="p-0.5 hover:bg-[#282d37] text-gray-400 hover:text-white rounded" title="Go up one folder">
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 10l7-7m0 0l7 7m-7-7v18"/>
          </svg>
        </button>
        <button @click="navigateTo('.')" class="p-0.5 hover:bg-[#282d37] text-gray-400 hover:text-white rounded" title="Go to User Home (~)">
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 12l2-2m0 0l7-7 7 7M5 10v10a1 1 0 001 1h3m10-11l2 2m-2-2v10a1 1 0 01-1 1h-3m-6 0a1 1 0 001-1v-4a1 1 0 011-1h2a1 1 0 011 1v4a1 1 0 001 1m-6 0h6"/>
          </svg>
        </button>
        <button @click="syncWithTerminal" class="p-0.5 hover:bg-[#282d37] text-gray-400 hover:text-blue-400 rounded" title="Sync with active shell path">
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13.828 10.172a4 4 0 00-5.656 0l-4 4a4 4 0 105.656 5.656l1.102-1.101m-.758-4.899a4 4 0 005.656 0l4-4a4 4 0 00-5.656-5.656l-1.1 1.1"/>
          </svg>
        </button>
        <button @click="loadFiles" class="p-0.5 hover:bg-[#282d37] text-gray-400 hover:text-white rounded" title="Refresh">
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"/>
          </svg>
        </button>

        <div class="h-3 w-[1px] bg-[#2e3440] mx-0.5"></div>

        <!-- Direct Path Input Mode -->
        <div v-if="isEditingPath" class="flex items-center flex-1 gap-1 min-w-0">
          <input 
            ref="pathInputRef"
            v-model="inputPath"
            @keyup.enter="commitPathInput"
            @keyup.esc="isEditingPath = false"
            placeholder="/path/to/folder"
            class="w-full bg-[#161920] border border-blue-500 rounded px-1.5 py-0.5 text-[11px] font-mono text-gray-100 outline-none"
          />
          <button @click="commitPathInput" class="p-0.5 hover:text-emerald-400 text-gray-400">
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7"/>
            </svg>
          </button>
        </div>

        <!-- Breadcrumbs Mode -->
        <div v-else class="flex items-center gap-0.5 overflow-x-auto truncate flex-1 scrollbar-none font-mono text-[11px]">
          <span 
            @click="navigateTo('/')" 
            class="hover:text-blue-400 cursor-pointer px-1 py-0.2 rounded hover:bg-[#282d37]"
          >/</span>
          <template v-for="(seg, idx) in pathSegments" :key="idx">
            <span class="text-gray-600">/</span>
            <span 
              @click="navigateTo(getSegmentPath(idx))" 
              class="hover:text-blue-400 cursor-pointer px-1 py-0.2 rounded hover:bg-[#282d37] truncate"
            >
              {{ seg }}
            </span>
          </template>
          <button 
            @click="startPathEdit" 
            class="p-0.5 text-gray-500 hover:text-gray-300 ml-auto shrink-0" 
            title="Edit path manually"
          >
            <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15.232 5.232l3.536 3.536m-2.036-5.036a2.5 2.5 0 113.536 3.536L6.5 21.036H3v-3.572L16.732 3.732z"/>
            </svg>
          </button>
        </div>
      </div>

      <!-- Action Toolbar -->
      <div class="flex items-center justify-between text-xs pt-1 flex-wrap gap-1">
        <div class="flex items-center gap-1 shrink-0">
          <!-- Hidden File Upload -->
          <input ref="fileInput" type="file" multiple class="hidden" @change="handleFileUpload">
          <button 
            @click="$refs.fileInput.click()" 
            class="px-2 py-0.5 bg-[#282d37] hover:bg-[#343b49] text-gray-200 rounded text-[11px] flex items-center gap-1 border border-[#3b4252]"
            title="Upload files"
          >
            <svg class="w-3 h-3 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"/>
            </svg>
            <span>Upload</span>
          </button>

          <button 
            @click="downloadFolderZip" 
            class="px-2 py-0.5 bg-[#282d37] hover:bg-[#343b49] text-gray-200 rounded text-[11px] flex items-center gap-1 border border-[#3b4252]"
            title="Download current directory as a ZIP file"
          >
            <svg class="w-3 h-3 text-yellow-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4"/>
            </svg>
            <span>ZIP</span>
          </button>
        </div>

        <div class="flex items-center gap-1 shrink-0">
          <button @click="promptNewFolder" class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-white rounded" title="New Folder">
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 13h6m-3-3v6m-9 1V7a2 2 0 012-2h6l2 2h6a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2z"/>
            </svg>
          </button>
          <button @click="promptNewFile" class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-white rounded" title="New File">
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/>
            </svg>
          </button>
        </div>
      </div>
    </div>

    <!-- Restricted Directory Warning Notice (Non-destructive) -->
    <div 
      v-if="restrictedNotice" 
      class="mx-2 mt-2 p-2 bg-amber-950/60 border border-amber-600/40 rounded text-xs text-amber-200 flex items-start justify-between gap-2 shrink-0 animate-fade-in"
    >
      <div class="flex items-start gap-1.5 min-w-0">
        <svg class="w-4 h-4 text-amber-400 shrink-0 mt-0.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"/>
        </svg>
        <div class="min-w-0">
          <p class="font-semibold text-[11px] text-amber-300">Access Restricted: {{ restrictedPath }}</p>
          <p class="text-[10px] text-amber-200/80 mt-0.5">
            Permission denied for session user. Displaying last accessible directory (<span class="font-mono text-gray-200">{{ currentPath }}</span>).
          </p>
        </div>
      </div>
      <button 
        @click="restrictedNotice = ''" 
        class="text-amber-400 hover:text-white p-0.5 shrink-0" 
        title="Dismiss notice"
      >
        <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
        </svg>
      </button>
    </div>

    <!-- Drag & Drop Overlay / File List -->
    <div 
      class="flex-1 overflow-y-auto relative"
      @dragover.prevent="isDragging = true"
      @dragleave.prevent="isDragging = false"
      @drop.prevent="handleDrop"
    >
      <!-- Drag Overlay -->
      <div 
        v-if="isDragging" 
        class="absolute inset-0 bg-blue-950/80 border-2 border-dashed border-blue-400 flex flex-col items-center justify-center z-10 p-4 text-center"
      >
        <svg class="w-10 h-10 text-blue-400 animate-bounce mb-2" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M7 16a4 4 0 01-.88-7.903A5 5 0 1115.9 6L16 6a5 5 0 011 9.9M15 13l-3-3m0 0l-3 3m3-3v12"/>
        </svg>
        <p class="text-xs font-semibold text-blue-200">Drop files here to upload to {{ currentPath }}</p>
      </div>

      <!-- Loading State -->
      <div v-if="loading" class="flex items-center justify-center py-12 text-xs text-gray-500 gap-2">
        <span class="w-3.5 h-3.5 rounded-full border-2 border-blue-500 border-t-transparent animate-spin"></span>
        <span>Loading remote files...</span>
      </div>

      <!-- Error Alert State -->
      <div v-else-if="errorMessage" class="p-3 bg-red-950/60 border border-red-600/50 m-2 rounded text-xs text-red-200 space-y-2">
        <div class="flex items-center gap-2">
          <svg class="w-4 h-4 text-red-400 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"/>
          </svg>
          <span class="font-semibold">Directory Access Error</span>
        </div>
        <p class="text-[11px] text-red-300 font-mono break-all">{{ errorMessage }}</p>
        <p v-if="errorMessage.toLowerCase().includes('permission denied')" class="text-[10px] text-gray-400 italic">
          This directory is restricted by Linux filesystem permissions for the SSH login user. To browse and edit root-only paths, connect directly with root credentials.
        </p>
        <div class="flex items-center gap-2 pt-1">
          <button @click="navigateTo('.')" class="px-2 py-1 bg-red-800 hover:bg-red-700 text-white rounded text-[10px] font-bold">Go to User Home (~)</button>
          <button @click="navigateTo('/')" class="px-2 py-1 bg-[#282d37] hover:bg-[#343b49] text-gray-200 rounded text-[10px]">Go to Root (/)</button>
        </div>
      </div>

      <!-- Empty Folder Notice -->
      <div v-else-if="sortedFiles.length === 0" class="text-center py-10 text-gray-500 text-xs">
        <p>No files in this directory.</p>
      </div>

      <!-- File Table -->
      <div v-else class="divide-y divide-[#222730]">
        <div 
          v-for="file in sortedFiles" 
          :key="file.path"
          @dblclick="handleFileDblClick(file)"
          class="group flex items-center justify-between px-2.5 py-1.5 hover:bg-[#282d37] text-xs cursor-pointer transition select-none"
        >
          <!-- Left: Icon & Name -->
          <div class="flex items-center gap-2 truncate flex-1 min-w-0">
            <!-- Folder Icon -->
            <svg v-if="file.is_dir" class="w-4 h-4 text-yellow-500 shrink-0" fill="currentColor" viewBox="0 0 20 20">
              <path d="M2 6a2 2 0 012-2h5l2 2h5a2 2 0 012 2v6a2 2 0 01-2 2H4a2 2 0 01-2-2V6z"/>
            </svg>
            <!-- File Icon -->
            <svg v-else class="w-4 h-4 text-gray-400 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M7 21h10a2 2 0 002-2V9.414a1 1 0 00-.293-.707l-5.414-5.414A1 1 0 0012.586 3H7a2 2 0 00-2 2v14a2 2 0 002 2z"/>
            </svg>

            <span class="truncate text-gray-200 group-hover:text-white" :class="file.is_dir ? 'font-medium' : ''">
              {{ file.name }}
            </span>
          </div>

          <!-- Right: Size & Actions -->
          <div class="flex items-center gap-2 shrink-0">
            <span class="text-[10px] text-gray-500 font-mono w-14 text-right">
              {{ file.is_dir ? 'DIR' : formatFileSize(file.size) }}
            </span>

            <!-- Quick Action Buttons -->
            <div class="flex items-center gap-1 opacity-0 group-hover:opacity-100 transition">
              <button 
                v-if="!file.is_dir" 
                @click.stop="$emit('open-editor', { connId, path: file.path, name: file.name })" 
                class="p-0.5 hover:text-blue-400 rounded" 
                title="Edit in Code Editor"
              >
                <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15.232 5.232l3.536 3.536m-2.036-5.036a2.5 2.5 0 113.536 3.536L6.5 21.036H3v-3.572L16.732 3.732z"/>
                </svg>
              </button>
              <button 
                @click.stop="downloadFile(file)" 
                class="p-0.5 hover:text-green-400 rounded" 
                title="Download"
              >
                <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4"/>
                </svg>
              </button>
              <button 
                @click.stop="deleteFile(file)" 
                class="p-0.5 hover:text-red-400 rounded" 
                title="Delete"
              >
                <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
                </svg>
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- SFTP Footer Status -->
    <div class="p-2 border-t border-[#2e3440] bg-[#161920] flex items-center justify-between text-[11px] text-gray-500">
      <span>{{ files.length }} items</span>
      <span class="truncate max-w-[150px] font-mono text-[10px] text-gray-400">{{ currentPath }}</span>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted } from 'vue'

const props = defineProps({
  connId: {
    type: String,
    required: true
  },
  activeCwd: {
    type: String,
    default: ''
  },
  isMobile: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits(['open-editor', 'close'])

const currentPath = ref(props.activeCwd || '.')
const files = ref([])
const loading = ref(false)
const followTerminal = ref(true)
const isDragging = ref(false)
const fileInput = ref(null)
const errorMessage = ref('')
const isEditingPath = ref(false)
const inputPath = ref('')
const pathInputRef = ref(null)

// Industry Standard UX Hardening State
const lastAccessiblePath = ref('')
const restrictedPath = ref('')
const restrictedNotice = ref('')

// Resizable Drawer Width (persisted to localStorage)
const drawerWidth = ref(parseInt(localStorage.getItem('binome_sftp_width') || '300', 10))
const isResizing = ref(false)

function startResize(e) {
  e.preventDefault()
  isResizing.value = true
  const startX = e.clientX
  const startWidth = drawerWidth.value

  const onMouseMove = (moveEvent) => {
    // Drawer is anchored to the right side of the screen.
    // Moving mouse left (smaller clientX) increases drawer width.
    // Moving mouse right (larger clientX) decreases drawer width.
    const delta = startX - moveEvent.clientX
    const minWidth = 180
    const maxWidth = Math.max(minWidth, window.innerWidth - 250)
    const newWidth = Math.min(Math.max(startWidth + delta, minWidth), Math.min(maxWidth, 750))
    drawerWidth.value = newWidth
  }

  const onMouseUp = () => {
    isResizing.value = false
    window.removeEventListener('mousemove', onMouseMove)
    window.removeEventListener('mouseup', onMouseUp)
    localStorage.setItem('binome_sftp_width', drawerWidth.value.toString())
    // Trigger window resize so xterm fit addon recalculates terminal width immediately
    window.dispatchEvent(new Event('resize'))
  }

  window.addEventListener('mousemove', onMouseMove)
  window.addEventListener('mouseup', onMouseUp)
}

onMounted(() => {
  if (props.activeCwd) {
    currentPath.value = props.activeCwd
  }
  loadFiles()
})

// Auto follow terminal path (OSC 7 / Poller)
watch(() => props.activeCwd, (newPath) => {
  if (!followTerminal.value || !newPath) return

  // Prevent snap-back loop: if terminal is resting in a restricted directory
  // (e.g. /root after sudo -s), hold follow-path on the last accessible directory
  // and do not spam SFTP or interrupt user browsing.
  if (restrictedPath.value && newPath === restrictedPath.value) {
    return
  }

  // If terminal moved to a new path, clear the restricted hold
  if (restrictedPath.value && newPath !== restrictedPath.value) {
    restrictedPath.value = ''
    restrictedNotice.value = ''
  }

  if (newPath !== currentPath.value) {
    currentPath.value = newPath
    loadFiles(true)
  }
})

// Auto reload when switching active terminal tabs
watch(() => props.connId, (newConn) => {
  if (newConn) {
    currentPath.value = props.activeCwd || '.'
    loadFiles()
  }
})

function startPathEdit() {
  inputPath.value = currentPath.value
  isEditingPath.value = true
  setTimeout(() => {
    if (pathInputRef.value) pathInputRef.value.focus()
  }, 50)
}

function commitPathInput() {
  isEditingPath.value = false
  if (inputPath.value.trim()) {
    navigateTo(inputPath.value.trim())
  }
}

function syncWithTerminal() {
  if (props.activeCwd) {
    navigateTo(props.activeCwd)
  }
}

// Path segments for breadcrumb navigation
const pathSegments = computed(() => {
  const p = currentPath.value.replace(/\/+$/, '')
  if (!p || p === '/') return []
  return p.split('/').filter(Boolean)
})

function getSegmentPath(index) {
  const segs = pathSegments.value.slice(0, index + 1)
  const joined = '/' + segs.join('/')
  return /^\/[a-zA-Z]:$/.test(joined) ? joined + '/' : joined
}

function navigateTo(p) {
  currentPath.value = p
  loadFiles()
}

function navigateUp() {
  const p = currentPath.value.replace(/\/+$/, '')
  // Stop at Windows SFTP drive root (e.g. /C: or /C:/) instead of navigating to invalid /
  if (/^\/[a-zA-Z]:$/.test(p)) {
    navigateTo(p + '/')
    return
  }
  const lastSlash = p.lastIndexOf('/')
  if (lastSlash <= 0) {
    navigateTo('/')
  } else {
    const parent = p.substring(0, lastSlash)
    navigateTo(/^\/[a-zA-Z]:$/.test(parent) ? parent + '/' : parent)
  }
}

// Load remote directory contents
async function loadFiles(isAutoFollow = false) {
  if (!props.connId) return
  loading.value = true
  errorMessage.value = ''
  const targetPath = currentPath.value || '.'

  try {
    const res = await fetch(`/api/sftp/list?conn_id=${encodeURIComponent(props.connId)}&path=${encodeURIComponent(targetPath)}`)
    if (res.ok) {
      const data = await res.json()
      if (Array.isArray(data)) {
        files.value = data
      } else if (data && typeof data === 'object') {
        files.value = Array.isArray(data.entries) ? data.entries : []
        if (data.path && data.path !== '.' && data.path !== '') {
          currentPath.value = data.path
        }
      }
      lastAccessiblePath.value = currentPath.value
      // Clear restricted notice if successfully loaded
      if (restrictedPath.value === targetPath) {
        restrictedPath.value = ''
        restrictedNotice.value = ''
      }
    } else {
      const errData = await res.json().catch(() => ({}))
      const isPerm = res.status === 403 ||
                     errData.code === 'PERMISSION_DENIED' ||
                     (errData.error && errData.error.toLowerCase().includes('permission denied'))

      if (isPerm) {
        // Industry Standard UX Hardening:
        // Do not wipe previous file listing! Keep last accessible directory visible.
        restrictedPath.value = targetPath
        restrictedNotice.value = `Access restricted for "${targetPath}". Displaying last accessible directory.`

        if (lastAccessiblePath.value && files.value.length > 0) {
          currentPath.value = lastAccessiblePath.value
          errorMessage.value = ''
        } else {
          errorMessage.value = errData.error || `Permission denied: ${targetPath}`
        }
      } else {
        errorMessage.value = errData.error || `HTTP ${res.status}: Failed to read path ${targetPath}`
        files.value = []
      }
    }
  } catch (err) {
    errorMessage.value = 'Network error: ' + err.message
    files.value = []
  } finally {
    loading.value = false
  }
}

// Sort folders first, then alphabetically
const sortedFiles = computed(() => {
  return [...files.value].sort((a, b) => {
    if (a.is_dir && !b.is_dir) return -1
    if (!a.is_dir && b.is_dir) return 1
    return a.name.localeCompare(b.name)
  })
})

function handleFileDblClick(file) {
  if (file.is_dir) {
    navigateTo(file.path)
  } else {
    emit('open-editor', { connId: props.connId, path: file.path, name: file.name })
  }
}

function formatFileSize(bytes) {
  if (bytes === 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

function downloadFile(file) {
  if (file.is_dir) {
    window.location.href = `/api/sftp/download-zip?conn_id=${encodeURIComponent(props.connId)}&path=${encodeURIComponent(file.path)}`
  } else {
    window.location.href = `/api/sftp/download?conn_id=${encodeURIComponent(props.connId)}&path=${encodeURIComponent(file.path)}`
  }
}

function downloadFolderZip() {
  window.location.href = `/api/sftp/download-zip?conn_id=${encodeURIComponent(props.connId)}&path=${encodeURIComponent(currentPath.value)}`
}

async function handleFileUpload(event) {
  const filesList = event.target.files
  if (!filesList || filesList.length === 0) return
  await uploadFiles(filesList)
  event.target.value = ''
}

async function handleDrop(event) {
  isDragging.value = false
  const filesList = event.dataTransfer.files
  if (!filesList || filesList.length === 0) return
  await uploadFiles(filesList)
}

async function uploadFiles(filesList) {
  for (const file of filesList) {
    const formData = new FormData()
    formData.append('file', file)
    try {
      await fetch(`/api/sftp/upload?conn_id=${encodeURIComponent(props.connId)}&path=${encodeURIComponent(currentPath.value)}`, {
        method: 'POST',
        body: formData
      })
    } catch (err) {
      console.error('File upload error:', err)
    }
  }
  loadFiles()
}

async function promptNewFolder() {
  const name = prompt('Enter new folder name:')
  if (!name || !name.trim()) return
  const fullPath = `${currentPath.value.replace(/\/+$/, '')}/${name.trim()}`
  await fetch('/api/sftp/action', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      conn_id: props.connId,
      action: 'mkdir',
      path: fullPath
    })
  })
  loadFiles()
}

async function promptNewFile() {
  const name = prompt('Enter new file name:')
  if (!name || !name.trim()) return
  const fullPath = `${currentPath.value.replace(/\/+$/, '')}/${name.trim()}`
  await fetch(`/api/sftp/write?conn_id=${encodeURIComponent(props.connId)}&path=${encodeURIComponent(fullPath)}`, {
    method: 'POST',
    body: ''
  })
  loadFiles()
  emit('open-editor', { connId: props.connId, path: fullPath, name: name.trim() })
}

async function deleteFile(file) {
  if (!confirm(`Are you sure you want to delete ${file.name}?`)) return
  await fetch('/api/sftp/action', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      conn_id: props.connId,
      action: 'remove',
      path: file.path
    })
  })
  loadFiles()
}
</script>
