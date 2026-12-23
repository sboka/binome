<template>
  <div class="h-[100dvh] w-screen flex flex-col bg-[#161920] text-gray-200 select-none overflow-hidden font-sans">
    <!-- Top Navbar -->
    <Navbar
      :multi-exec="multiExec"
      :show-sftp="showSftp"
      :show-sidebar="showSidebar"
      :layout="currentLayout"
      @open-session-modal="openNewSessionModal"
      @open-import-modal="showImportModal = true"
      @open-export-modal="showExportModal = true"
      @open-mcp-modal="showMCPModal = true"
      @toggle-multiexec="multiExec = !multiExec"
      @quick-connect="handleQuickConnect"
      @set-layout="setLayout"
      @toggle-sftp="showSftp = !showSftp"
      @toggle-sidebar="showSidebar = !showSidebar"
    />

    <!-- Main Workspace Area -->
    <div class="flex-1 flex overflow-hidden relative min-h-0">
      <!-- Left Sidebar Mobile Backdrop -->
      <div 
        v-if="isMobile && showSidebar" 
        class="fixed inset-0 bg-black/60 backdrop-blur-sm z-40 transition-opacity animate-in fade-in duration-150"
        @click="showSidebar = false"
      ></div>

      <!-- Left Sidebar Container (Slide-over on mobile, flex item on desktop) -->
      <div
        v-if="showSidebar"
        :class="isMobile 
          ? 'fixed inset-y-0 left-0 z-50 w-72 max-w-[85vw] shadow-2xl flex flex-col bg-[#1a1d24] animate-in slide-in-from-left duration-200' 
          : 'h-full shrink-0 flex flex-col'"
      >
        <Sidebar
          :sessions="sessions"
          :active-session-ids="activeSessionIds"
          @collapse="showSidebar = false"
          @connect-session="openTab"
          @edit-session="editSession"
          @duplicate-session="duplicateSession"
          @delete-session="handleRequestDeleteSession"
          @delete-batch="handleRequestDeleteBatch"
          @delete-folder="handleRequestDeleteFolder"
          @refresh-sessions="fetchSessions"
          @open-session-modal="openNewSessionModal"
          @open-import-modal="showImportModal = true"
        />
      </div>

      <!-- Collapsed Sidebar Strip (Desktop only) -->
      <div 
        v-if="!showSidebar && !isMobile" 
        @click="showSidebar = true"
        class="w-6 bg-[#1a1d24] border-r border-[#2e3440] hover:bg-[#282d37] flex flex-col items-center justify-between py-3 cursor-pointer select-none text-gray-400 hover:text-white transition group z-10 shrink-0"
        title="Click to expand Sessions Sidebar"
      >
        <button class="p-0.5 group-hover:text-blue-400 transition" title="Expand Sessions">
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 5l7 7-7 7"/>
          </svg>
        </button>
        <span class="text-[10px] uppercase font-bold tracking-widest rotate-90 whitespace-nowrap text-gray-500 group-hover:text-blue-400">Sessions</span>
        <div class="w-1.5 h-1.5 rounded-full bg-blue-500/50"></div>
      </div>

      <!-- Center: Tabbed Terminal / Split View Area -->
      <main class="flex-1 flex flex-col overflow-hidden bg-[#12141a] min-w-0">
        <!-- Tab Bar -->
        <div class="h-9 bg-[#1a1d24] border-b border-[#2e3440] flex items-center justify-between px-2 gap-1 overflow-x-auto select-none shrink-0">
          <div class="flex items-center gap-1 overflow-x-auto flex-1 scrollbar-none">
            <div
              v-for="(tab, index) in tabs"
              :key="tab.id"
              @click="activeTabIndex = index"
              class="group flex items-center gap-2 px-3 py-1 text-xs rounded-t transition cursor-pointer border-t-2 shrink-0 max-w-[200px]"
              :class="activeTabIndex === index 
                ? 'bg-[#161920] text-white border-blue-500 font-medium' 
                : 'text-gray-400 hover:bg-[#20242d] hover:text-gray-200 border-transparent'"
            >
              <!-- Protocol Icon -->
              <span v-if="tab.session.protocol === 'rdp'" class="w-2 h-2 rounded-full bg-purple-400"></span>
              <span v-else class="w-2 h-2 rounded-full bg-emerald-400"></span>

              <span class="truncate">{{ tab.title }}</span>

              <!-- Close Tab Button -->
              <button
                @click.stop="closeTab(index)"
                class="opacity-0 group-hover:opacity-100 p-0.5 hover:bg-[#282d37] hover:text-white rounded text-gray-500 transition"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
                </svg>
              </button>
            </div>

            <!-- New Tab (+) Button -->
            <button
              @click="openNewSessionModal"
              class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-white rounded transition"
              title="Open New Session Tab"
            >
              <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/>
              </svg>
            </button>
          </div>

          <!-- Multi-Exec Floating Indicator -->
          <div v-if="multiExec" class="flex items-center gap-1.5 px-2 py-0.5 rounded bg-red-950/80 border border-red-600/60 text-red-300 text-[10px] font-bold tracking-wider uppercase animate-pulse">
            <span class="w-1.5 h-1.5 rounded-full bg-red-500"></span>
            <span>Multi-Exec Broadcast ON</span>
          </div>
        </div>

        <!-- Terminal Workspace Content -->
        <div class="flex-1 relative overflow-hidden bg-[#161920]">
          <!-- Welcome Screen if No Tabs Open -->
          <div v-if="tabs.length === 0" class="h-full flex flex-col items-center justify-center p-6 text-center select-none space-y-4">
            <div class="w-16 h-16 rounded-2xl bg-gradient-to-tr from-blue-600/30 to-indigo-600/30 border border-blue-500/30 flex items-center justify-center text-blue-400 shadow-xl">
              <svg class="w-8 h-8" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 9l3 3-3 3m5 0h3M5 20h14a2 2 0 002-2V6a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z"/>
              </svg>
            </div>
            <div>
              <h2 class="text-lg font-bold text-white tracking-wide">Binôme Terminal Ready</h2>
              <p class="text-xs text-gray-400 mt-1 max-w-sm mx-auto">
                Select a saved session from the sidebar, use Quick Connect, or import your existing configuration to start.
              </p>
            </div>
            <div class="flex items-center gap-3 pt-2">
              <button 
                @click="openNewSessionModal" 
                class="px-4 py-2 bg-blue-600 hover:bg-blue-500 text-white rounded-lg text-xs font-semibold shadow transition"
              >
                + New Session
              </button>
              <button 
                @click="showImportModal = true" 
                class="px-4 py-2 bg-[#282d37] hover:bg-[#343b49] text-gray-200 border border-[#3b4252] rounded-lg text-xs font-semibold transition"
              >
                Import ~/.ssh/config
              </button>
            </div>
          </div>

          <!-- Active Tabs Layouts -->
          <div v-else class="h-full w-full flex flex-col">
            <!-- Container for Single / Split layouts (All tabs kept mounted) -->
            <div 
              class="flex-1 overflow-hidden"
              :class="currentLayout === 'single' ? 'relative w-full h-full' : ('grid h-full w-full ' + getLayoutGridClass())"
            >
              <div 
                v-for="(tab, index) in tabs" 
                :key="tab.id"
                v-show="isTabVisible(index)"
                @click="activeTabIndex = index"
                class="relative h-full w-full overflow-hidden border border-[#222730]"
              >
                <!-- RDP View -->
                <RDPView 
                  v-if="tab.session.protocol === 'rdp'" 
                  :session="tab.session" 
                />

                <!-- Terminal View -->
                <TerminalTab
                  v-else
                  :ref="el => setTerminalRef(el, tab.id)"
                  :session="tab.session"
                  :active="activeTabIndex === index"
                  :multi-exec="multiExec"
                  :is-mobile="isMobile"
                  @init-connection="data => handleConnInit(tab, data)"
                  @cwd-changed="newCwd => handleCwdChange(tab, newCwd)"
                  @telemetry-update="metrics => handleTelemetryUpdate(tab, metrics)"
                  @broadcast-input="data => handleBroadcast(tab.id, data)"
                />
              </div>
            </div>

            <!-- Host Live Snapshot Bar (Bottom of active terminal) -->
            <TelemetryBar
              v-if="activeTab && activeTab.session.protocol !== 'rdp'"
              :metrics="activeTab.metrics"
            />
          </div>
        </div>
      </main>

      <!-- Right SFTP Drawer Mobile Backdrop -->
      <div 
        v-if="isMobile && showSftp && activeTab && activeTab.connId" 
        class="fixed inset-0 bg-black/60 backdrop-blur-sm z-40 transition-opacity animate-in fade-in duration-150"
        @click="showSftp = false"
      ></div>

      <!-- Right SFTP Drawer (Slide-over on mobile, flex item on desktop) -->
      <div
        v-if="showSftp && activeTab && activeTab.connId"
        :class="isMobile 
          ? 'fixed inset-y-0 right-0 z-50 w-80 max-w-[90vw] shadow-2xl flex flex-col bg-[#1a1d24] animate-in slide-in-from-right duration-200' 
          : 'h-full shrink-0 flex flex-col'"
      >
        <SFTPDrawer
          :conn-id="activeTab.connId"
          :active-cwd="activeTab.cwd"
          :is-mobile="isMobile"
          @open-editor="openEditor"
          @close="showSftp = false"
        />
      </div>
    </div>

    <!-- Modals -->
    <CodeEditorModal
      v-if="editorTarget"
      :conn-id="editorTarget.connId"
      :file-path="editorTarget.path"
      :file-name="editorTarget.name"
      @close="editorTarget = null"
    />

    <ImportModal
      v-if="showImportModal"
      @close="showImportModal = false"
      @imported="fetchSessions"
    />

    <ExportModal
      v-if="showExportModal"
      :sessions="sessions"
      :available-folders="availableFolders"
      @close="showExportModal = false"
    />

    <MCPModal
      v-if="showMCPModal"
      @close="showMCPModal = false"
    />

    <SessionModal
      v-if="showSessionModal"
      :session="editingSession"
      :existing-folders="availableFolders"
      @close="showSessionModal = false"
      @saved="handleSessionSaved"
    />

    <ConfirmDeleteModal
      :show="deleteModal.show"
      :mode="deleteModal.mode"
      :target="deleteModal.target"
      :folder-name="deleteModal.folderName"
      :session-count="deleteModal.sessionCount"
      :is-active="deleteModal.isActive"
      @close="deleteModal.show = false"
      @confirm-delete-session="handleConfirmDeleteSession"
      @confirm-delete-folder="handleConfirmDeleteFolder"
      @confirm-batch-delete="handleConfirmDeleteBatch"
    />

    <!-- Undo Toast Notification Floating Banner -->
    <div 
      v-if="undoToast.visible" 
      class="fixed bottom-6 right-6 z-50 flex flex-col bg-[#1e222b] border border-blue-500/50 shadow-2xl rounded-xl overflow-hidden min-w-[320px] max-w-md animate-in fade-in slide-in-from-bottom-4 duration-200 select-none"
    >
      <div class="flex items-center justify-between p-3.5 gap-3">
        <div class="flex items-center gap-2.5 min-w-0 flex-1">
          <div class="p-1.5 rounded-full bg-blue-950/80 text-blue-400 shrink-0 border border-blue-700/40">
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
            </svg>
          </div>
          <div class="truncate text-xs">
            <span class="text-gray-300">Deleted session </span>
            <span class="font-semibold text-white truncate">"{{ undoToast.session?.name }}"</span>
          </div>
        </div>
        
        <div class="flex items-center gap-2 shrink-0">
          <button 
            @click="undoDelete" 
            class="px-2.5 py-1 text-xs font-semibold bg-blue-600 hover:bg-blue-500 text-white rounded-md shadow transition flex items-center gap-1"
          >
            <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 10h10a8 8 0 018 8v2M3 10l6 6m-6-6l6-6"/>
            </svg>
            <span>Undo</span>
          </button>
          <button 
            @click="dismissUndoToast" 
            class="p-1 text-gray-500 hover:text-gray-300 rounded transition"
            title="Dismiss notification"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
            </svg>
          </button>
        </div>
      </div>
      <!-- Animated countdown progress bar -->
      <div class="h-1 bg-[#161920] w-full overflow-hidden">
        <div 
          class="h-full bg-blue-500 transition-all ease-linear"
          :style="{ width: `${undoToast.progress}%`, transitionDuration: '100ms' }"
        ></div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted } from 'vue'
import Navbar from './components/Navbar.vue'
import Sidebar from './components/Sidebar.vue'
import TerminalTab from './components/TerminalTab.vue'
import TelemetryBar from './components/TelemetryBar.vue'
import SFTPDrawer from './components/SFTPDrawer.vue'
import CodeEditorModal from './components/CodeEditorModal.vue'
import ImportModal from './components/ImportModal.vue'
import ExportModal from './components/ExportModal.vue'
import MCPModal from './components/MCPModal.vue'
import SessionModal from './components/SessionModal.vue'
import ConfirmDeleteModal from './components/ConfirmDeleteModal.vue'
import RDPView from './components/RDPView.vue'

// Device & Responsive State
const isMobile = ref(typeof window !== 'undefined' ? window.innerWidth < 768 : false)

function handleResize() {
  const mobile = window.innerWidth < 768
  if (mobile !== isMobile.value) {
    isMobile.value = mobile
    if (mobile) {
      showSidebar.value = false
      showSftp.value = false
    }
  }
}

// Application State
const sessions = ref([])
const tabs = ref([])
const activeTabIndex = ref(0)
const multiExec = ref(false)
const showSftp = ref(true)
const showSidebar = ref(true)
const currentLayout = ref('single') // 'single', 'split-v', 'split-h', 'quad'

// Modals State
const showImportModal = ref(false)
const showExportModal = ref(false)
const showMCPModal = ref(false)
const showSessionModal = ref(false)
const editingSession = ref(null)
const editorTarget = ref(null)

// Terminal ref tracking for MultiExec broadcasts
const terminalRefs = new Map()

function setTerminalRef(el, id) {
  if (el) {
    terminalRefs.set(id, el)
  } else {
    terminalRefs.delete(id)
  }
}

const activeTab = computed(() => {
  if (tabs.value.length === 0) return null
  return tabs.value[activeTabIndex.value] || tabs.value[0]
})

const hasLiveSessions = computed(() =>
  tabs.value.some(t => {
    const comp = terminalRefs.get(t.id)
    return comp && (comp.status === 'connecting' || comp.status === 'connected')
  })
)

function handleBeforeUnload(e) {
  if (!hasLiveSessions.value) return
  e.preventDefault()
  e.returnValue = ''
}

const availableFolders = computed(() => {
  const folders = new Set(['Default'])
  if (Array.isArray(sessions.value)) {
    for (const s of sessions.value) {
      if (s.folder && s.folder.trim()) {
        folders.add(s.folder.trim())
      }
    }
  }
  return Array.from(folders).sort((a, b) => {
    if (a === 'Default') return -1
    if (b === 'Default') return 1
    return a.localeCompare(b)
  })
})

onMounted(() => {
  window.addEventListener('resize', handleResize)
  window.addEventListener('beforeunload', handleBeforeUnload)
  if (isMobile.value) {
    showSidebar.value = false
    showSftp.value = false
  }
  fetchSessions()
})

onUnmounted(() => {
  window.removeEventListener('resize', handleResize)
  window.removeEventListener('beforeunload', handleBeforeUnload)
})

// Fetch all saved sessions from backend DB
async function fetchSessions() {
  try {
    const res = await fetch('/api/sessions')
    if (res.ok) {
      sessions.value = await res.json()
    }
  } catch (err) {
    console.error('Failed to load sessions:', err)
  }
}

// Open new tab for session
function openTab(session) {
  if (isMobile.value) {
    showSidebar.value = false
  }
  const newTab = {
    id: 'tab-' + Math.random().toString(36).substring(2, 10),
    title: session.name || session.host,
    session: { ...session },
    connId: null,
    cwd: '',
    metrics: {}
  }
  tabs.value.push(newTab)
  activeTabIndex.value = tabs.value.length - 1
}

function closeTab(index) {
  const tab = tabs.value[index]
  if (tab) {
    terminalRefs.delete(tab.id)
  }
  tabs.value.splice(index, 1)
  if (activeTabIndex.value >= tabs.value.length) {
    activeTabIndex.value = Math.max(0, tabs.value.length - 1)
  }
}

// Quick connect handler
function handleQuickConnect(input) {
  if (!input?.trim()) return
  let user = ''
  let host = input
  let port = 22

  if (input.includes('@')) {
    const parts = input.split('@')
    user = parts[0]
    host = parts[1]
  }

  if (host.includes(':')) {
    const parts = host.split(':')
    host = parts[0]
    port = parseInt(parts[1], 10) || 22
  }

  const quickSession = {
    id: '',
    name: input,
    protocol: 'ssh',
    host,
    port,
    username: user
  }

  openTab(quickSession)
}

// Connection lifecycle callbacks from TerminalTab
function handleConnInit(tab, data) {
  tab.connId = data.connId
  if (data.cwd) tab.cwd = data.cwd
}

function handleCwdChange(tab, newCwd) {
  tab.cwd = newCwd
}

function handleTelemetryUpdate(tab, metrics) {
  tab.metrics = metrics
}

// MultiExec keystroke broadcast handler
function handleBroadcast(sourceTabId, data) {
  for (const [id, comp] of terminalRefs.entries()) {
    if (id !== sourceTabId && comp && comp.injectInput) {
      comp.injectInput(data)
    }
  }
}

// Layout Management
function setLayout(layout) {
  currentLayout.value = layout
}

function getLayoutGridClass() {
  switch (currentLayout.value) {
    case 'split-v':
      return 'grid-cols-2 grid-rows-1'
    case 'split-h':
      return 'grid-cols-1 grid-rows-2'
    case 'quad':
      return 'grid-cols-2 grid-rows-2'
    default:
      return 'grid-cols-1 grid-rows-1'
  }
}

function isTabVisible(index) {
  if (currentLayout.value === 'single') {
    return index === activeTabIndex.value
  }
  if (currentLayout.value === 'split-v' || currentLayout.value === 'split-h') {
    return index < 2
  }
  if (currentLayout.value === 'quad') {
    return index < 4
  }
  return true
}

// Active sessions set for sidebar indicators
const activeSessionIds = computed(() => tabs.value.map(t => t.session.id).filter(Boolean))

// Delete Confirmation Modal State
const deleteModal = ref({
  show: false,
  mode: 'session',
  target: null,
  folderName: '',
  sessionCount: 0,
  isActive: false
})

// Undo Toast State
const undoToast = ref({
  visible: false,
  session: null,
  progress: 100
})
let undoTimer = null
let undoInterval = null

// Modals Handlers
function openNewSessionModal(payload) {
  if (payload && payload.defaultFolder) {
    editingSession.value = { folder: payload.defaultFolder }
  } else {
    editingSession.value = null
  }
  showSessionModal.value = true
}

function editSession(sess) {
  editingSession.value = { ...sess }
  showSessionModal.value = true
}

function duplicateSession(sess) {
  editingSession.value = {
    ...sess,
    id: '', // Blank ID ensures saving generates a new UUID
    source_id: sess.id, // Server copies encrypted credentials from the source session
    name: `${sess.name} (Copy)`
  }
  showSessionModal.value = true
}

function handleSessionSaved(payload) {
  fetchSessions()
  if (payload && payload.session) {
    if (payload.connect) {
      openTab(payload.session)
    }
  } else if (payload && payload.id) {
    // Fallback for legacy direct session payload
    openTab(payload)
  }
}

// Session & Folder Deletion Handlers
function handleRequestDeleteSession(sess) {
  deleteModal.value = {
    show: true,
    mode: 'session',
    target: sess,
    folderName: sess.folder || 'Default',
    sessionCount: 1,
    isActive: tabs.value.some(t => t.session.id === sess.id)
  }
}

function handleRequestDeleteFolder({ name, count }) {
  deleteModal.value = {
    show: true,
    mode: 'folder',
    target: null,
    folderName: name,
    sessionCount: count,
    isActive: false
  }
}

function handleRequestDeleteBatch(sessionIds) {
  if (!sessionIds || sessionIds.length === 0) return
  deleteModal.value = {
    show: true,
    mode: 'batch-sessions',
    target: sessionIds,
    folderName: '',
    sessionCount: sessionIds.length,
    isActive: false
  }
}

async function handleConfirmDeleteSession(sess) {
  if (!sess || !sess.id) return
  try {
    const res = await fetch(`/api/sessions/${sess.id}`, { method: 'DELETE' })
    if (res.ok) {
      fetchSessions()
      showUndoToast(sess)
    }
  } catch (err) {
    console.error('Delete session error:', err)
  }
}

async function handleConfirmDeleteBatch(sessionIds) {
  if (!sessionIds || sessionIds.length === 0) return
  try {
    const res = await fetch('/api/sessions/batch-delete', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ids: sessionIds })
    })
    if (res.ok) {
      fetchSessions()
    }
  } catch (err) {
    console.error('Batch delete error:', err)
  }
}

async function handleConfirmDeleteFolder({ name, deleteSessions }) {
  if (!name) return
  try {
    const res = await fetch(`/api/folders/${encodeURIComponent(name)}?deleteSessions=${deleteSessions}`, { method: 'DELETE' })
    if (res.ok) {
      fetchSessions()
    }
  } catch (err) {
    console.error('Delete folder error:', err)
  }
}

function showUndoToast(sess) {
  dismissUndoToast()
  undoToast.value = {
    visible: true,
    session: sess,
    progress: 100
  }
  const duration = 6000
  const intervalTime = 100
  const step = (intervalTime / duration) * 100

  undoInterval = setInterval(() => {
    undoToast.value.progress = Math.max(0, undoToast.value.progress - step)
  }, intervalTime)

  undoTimer = setTimeout(() => {
    dismissUndoToast()
  }, duration)
}

function dismissUndoToast() {
  if (undoTimer) clearTimeout(undoTimer)
  if (undoInterval) clearInterval(undoInterval)
  undoToast.value.visible = false
  undoToast.value.session = null
}

async function undoDelete() {
  const sess = undoToast.value.session
  dismissUndoToast()
  if (!sess) return
  try {
    const res = await fetch('/api/sessions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(sess)
    })
    if (res.ok) {
      fetchSessions()
    }
  } catch (err) {
    console.error('Undo delete error:', err)
  }
}

function openEditor(target) {
  editorTarget.value = target
}
</script>
