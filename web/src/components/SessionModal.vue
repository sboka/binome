<template>
  <div class="fixed inset-0 z-50 bg-black/75 backdrop-blur-sm flex items-center justify-center p-4">
    <div class="bg-[#1a1d24] border border-[#2e3440] rounded-lg shadow-2xl w-full max-w-xl flex flex-col overflow-hidden animate-in fade-in zoom-in-95 duration-150">
      <!-- Modal Header -->
      <div class="h-12 bg-[#161920] border-b border-[#2e3440] px-4 flex items-center justify-between shrink-0 select-none">
        <div class="flex items-center gap-2">
          <svg class="w-4 h-4 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065z"/>
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 12a3 3 0 11-6 0 3 3 0 016 0z"/>
          </svg>
          <span class="text-sm font-semibold text-gray-200">{{ form.id ? 'Edit Session' : 'New Session Settings' }}</span>
        </div>
        <button @click="$emit('close')" class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-white rounded transition">
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
          </svg>
        </button>
      </div>

      <!-- Protocol Selector -->
      <div class="px-3 sm:px-5 pt-3 sm:pt-4 pb-2 bg-[#161920]/50 border-b border-[#2e3440] flex flex-wrap sm:flex-nowrap items-center gap-2 sm:gap-3">
        <label 
          @click="form.protocol = 'ssh'; form.port = form.port === 3389 ? 22 : form.port"
          :class="form.protocol === 'ssh' ? 'bg-blue-600 text-white' : 'bg-[#12141a] text-gray-400 hover:text-gray-200 border border-[#2e3440]'"
          class="flex items-center gap-2 px-3 py-1.5 rounded text-xs font-semibold cursor-pointer transition"
        >
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 9l3 3-3 3m5 0h3M5 20h14a2 2 0 002-2V6a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z"/>
          </svg>
          <span>SSH (Shell & SFTP)</span>
        </label>

        <label 
          @click="form.protocol = 'rdp'; form.port = form.port === 22 ? 3389 : form.port"
          :class="form.protocol === 'rdp' ? 'bg-purple-600 text-white' : 'bg-[#12141a] text-gray-400 hover:text-gray-200 border border-[#2e3440]'"
          class="flex items-center gap-2 px-3 py-1.5 rounded text-xs font-semibold cursor-pointer transition"
        >
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9.75 17L9 20l-1 1h8l-1-1-.75-3M3 13h18M5 17h14a2 2 0 002-2V5a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z"/>
          </svg>
          <span>RDP (Remote Desktop)</span>
        </label>
      </div>

      <!-- Form Inputs -->
      <div class="p-5 space-y-4 max-h-[60vh] overflow-y-auto">
        <!-- RDP File Import Bar -->
        <div v-if="form.protocol === 'rdp'" class="p-3 bg-[#12141a] border border-[#2e3440] rounded-lg flex items-center justify-between">
          <div class="flex items-center gap-2">
            <svg class="w-5 h-5 text-purple-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"/>
            </svg>
            <div>
              <div class="text-xs font-semibold text-gray-200">Import from .rdp file</div>
              <div class="text-[10px] text-gray-500">Auto-fill host, port, and username from an existing .rdp shortcut</div>
            </div>
          </div>
          <input ref="rdpFileInputRef" type="file" accept=".rdp" class="hidden" @change="handleRdpFileImport">
          <button 
            type="button" 
            @click="$refs.rdpFileInputRef.click()" 
            class="px-2.5 py-1 text-xs bg-purple-900/40 hover:bg-purple-800/60 text-purple-300 border border-purple-700/50 rounded transition"
          >
            Browse .rdp
          </button>
        </div>

        <!-- Name & Folder -->
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label class="block text-xs font-medium text-gray-300 mb-1">Session Name *</label>
            <input 
              v-model="form.name" 
              placeholder="e.g. Web Server Production" 
              class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded px-2.5 py-1.5 text-xs text-gray-200 outline-none"
            />
          </div>
          <!-- Folder / Category Combobox -->
          <div class="relative" ref="folderComboboxRef">
            <div class="flex items-center justify-between mb-1">
              <label class="block text-xs font-medium text-gray-300">Folder / Category</label>
              <span class="text-[10px] text-gray-500 font-normal">Select or type</span>
            </div>
            <div class="relative">
              <input 
                v-model="form.folder" 
                @focus="openFolderDropdown"
                @input="openFolderDropdown"
                @keydown.down.prevent="navigateFolderDropdown(1)"
                @keydown.up.prevent="navigateFolderDropdown(-1)"
                @keydown.enter.prevent="selectHighlightedFolder"
                @keydown.esc="closeFolderDropdown"
                placeholder="e.g. Production or Staging" 
                class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded pl-2.5 pr-8 py-1.5 text-xs text-gray-200 outline-none transition"
              />
              <button 
                type="button" 
                @mousedown.prevent="toggleFolderDropdown"
                tabindex="-1"
                class="absolute right-1 top-1/2 -translate-y-1/2 p-1 text-gray-400 hover:text-gray-200 rounded transition"
                title="Toggle categories"
              >
                <svg class="w-3.5 h-3.5 transition-transform duration-150" :class="{ 'rotate-180': isFolderDropdownOpen }" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7"/>
                </svg>
              </button>
            </div>

            <!-- Autocomplete / Category Dropdown -->
            <div 
              v-if="isFolderDropdownOpen" 
              class="absolute left-0 right-0 mt-1 max-h-44 overflow-y-auto bg-[#1a1d24] border border-[#2e3440] rounded-lg shadow-2xl z-50 py-1 text-xs divide-y divide-[#282d37]"
            >
              <!-- List of matching existing categories -->
              <div v-if="filteredFolders.length > 0">
                <button
                  v-for="(f, idx) in filteredFolders"
                  :key="f"
                  type="button"
                  @mousedown.prevent="selectFolder(f)"
                  @mouseenter="highlightedIndex = idx"
                  class="w-full px-2.5 py-1.5 text-left flex items-center justify-between gap-2 transition"
                  :class="[
                    highlightedIndex === idx ? 'bg-blue-600/20 text-blue-200' : 'text-gray-300 hover:bg-[#202530]',
                    form.folder === f ? 'font-semibold text-blue-400' : ''
                  ]"
                >
                  <span class="flex items-center gap-1.5 truncate">
                    <svg class="w-3.5 h-3.5 text-amber-400/90 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                      <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 7v10a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-6l-2-2H5a2 2 0 00-2 2z"/>
                    </svg>
                    <span class="truncate">{{ f }}</span>
                  </span>
                  <span v-if="form.folder === f" class="text-[10px] bg-blue-500/20 text-blue-300 px-1.5 py-0.5 rounded shrink-0">
                    Active
                  </span>
                </button>
              </div>

              <!-- Option to create new category if entered text is novel -->
              <div v-if="canCreateNewCategory">
                <button
                  type="button"
                  @mousedown.prevent="selectFolder(form.folder.trim())"
                  @mouseenter="highlightedIndex = filteredFolders.length"
                  class="w-full px-2.5 py-1.5 text-left flex items-center gap-1.5 text-emerald-400 hover:bg-emerald-950/30 transition"
                  :class="highlightedIndex === filteredFolders.length ? 'bg-emerald-950/40 text-emerald-300' : ''"
                >
                  <svg class="w-3.5 h-3.5 shrink-0 text-emerald-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/>
                  </svg>
                  <span class="truncate">Use "<strong>{{ form.folder.trim() }}</strong>"</span>
                </button>
              </div>

              <!-- No matches found and no text -->
              <div v-if="filteredFolders.length === 0 && !canCreateNewCategory" class="px-3 py-2 text-gray-500 text-center italic text-[11px]">
                No categories available
              </div>
            </div>
          </div>
        </div>

        <!-- Host & Port -->
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div class="sm:col-span-2">
            <label class="block text-xs font-medium text-gray-300 mb-1">Remote Host *</label>
            <input 
              v-model="form.host" 
              placeholder="IP address or domain" 
              class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded px-2.5 py-1.5 text-xs text-gray-200 outline-none"
            />
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-300 mb-1">Port</label>
            <input 
              v-model.number="form.port" 
              type="number" 
              class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded px-2.5 py-1.5 text-xs text-gray-200 outline-none"
            />
          </div>
        </div>

        <!-- Username & Auth -->
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label class="block text-xs font-medium text-gray-300 mb-1">Username</label>
            <input 
              v-model="form.username" 
              placeholder="e.g. root" 
              class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded px-2.5 py-1.5 text-xs text-gray-200 outline-none"
            />
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-300 mb-1">Password</label>
            <input 
              v-model="form.password" 
              type="password" 
              placeholder="Password (optional)" 
              class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded px-2.5 py-1.5 text-xs text-gray-200 outline-none"
            />
          </div>
        </div>

        <!-- Private Key Area (for SSH) -->
        <div v-if="form.protocol === 'ssh'" class="space-y-2 bg-[#12141a] p-3 rounded-lg border border-[#2e3440]">
          <div class="flex flex-wrap sm:flex-nowrap items-center justify-between gap-2">
            <label class="text-xs font-semibold text-gray-300 flex items-center gap-1.5">
              <svg class="w-3.5 h-3.5 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 7a2 2 0 012 2m4 0a6 6 0 01-7.743 5.743L11 17H9v2H7v2H4a1 1 0 01-1-1v-2.586a1 1 0 01.293-.707l5.964-5.964A6 6 0 1121 9z"/>
              </svg>
              <span>SSH Private Key (Optional)</span>
            </label>
            <div class="flex items-center gap-2">
              <input ref="keyFileInputRef" type="file" class="hidden" @change="handleKeyFileUpload">
              <button 
                type="button" 
                @click="$refs.keyFileInputRef.click()" 
                class="px-2 py-0.5 bg-[#282d37] hover:bg-[#343b49] text-blue-400 border border-[#3b4252] rounded text-[11px] flex items-center gap-1 transition"
                title="Upload private key file (.pem, .key, id_rsa, id_ed25519)"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"/>
                </svg>
                <span>Browse Key File</span>
              </button>
              <button 
                v-if="form.key_content" 
                type="button" 
                @click="clearKey" 
                class="text-[11px] text-red-400 hover:text-red-300"
              >
                Clear
              </button>
            </div>
          </div>

          <!-- Key Badge if loaded from file -->
          <div v-if="loadedKeyName" class="flex items-center justify-between px-2.5 py-1 bg-blue-950/40 border border-blue-700/50 rounded text-xs text-blue-300">
            <span class="truncate flex items-center gap-1.5">
              <span class="w-1.5 h-1.5 rounded-full bg-blue-400"></span>
              {{ loadedKeyName }}
            </span>
            <span class="text-[10px] text-blue-400 font-mono">{{ formatBytes(form.key_content.length) }}</span>
          </div>

          <!-- Key Content Textarea -->
          <textarea
            v-model="form.key_content"
            rows="3"
            placeholder="Paste OpenSSH Private Key (-----BEGIN OPENSSH PRIVATE KEY-----) or click 'Browse Key File'"
            class="w-full bg-[#161920] border border-[#2e3440] focus:border-blue-500 rounded p-2 text-xs font-mono text-gray-200 outline-none resize-none"
          ></textarea>

          <!-- Passphrase -->
          <div>
            <label class="block text-[11px] text-gray-400 mb-0.5">Key Passphrase (if encrypted)</label>
            <input 
              v-model="form.passphrase" 
              type="password" 
              placeholder="Passphrase" 
              class="w-full bg-[#161920] border border-[#2e3440] focus:border-blue-500 rounded px-2.5 py-1 text-xs text-gray-200 outline-none"
            />
          </div>
        </div>

        <!-- Advanced Options -->
        <div v-if="form.protocol === 'ssh'" class="space-y-3 pt-1 border-t border-[#2e3440]">
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label class="block text-xs font-medium text-gray-300 mb-1">Execute Command on Connect</label>
              <input 
                v-model="form.initial_command" 
                placeholder="e.g. tmux new -A -s main" 
                class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded px-2.5 py-1.5 text-xs text-gray-200 outline-none"
              />
            </div>
            <div>
              <label class="block text-xs font-medium text-gray-300 mb-1">SSH Host Key Verification</label>
              <select
                v-model="form.strict_host_key_checking"
                class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded px-2.5 py-1.5 text-xs text-gray-200 outline-none"
              >
                <option value="">Accept-New (Trust on First Use)</option>
                <option value="yes">Strict (Must Match Known Host)</option>
                <option value="no">Off (Skip Verification)</option>
              </select>
            </div>
          </div>
        </div>
      </div>

      <!-- Modal Footer -->
      <div class="h-12 bg-[#161920] border-t border-[#2e3440] px-4 flex items-center justify-between shrink-0 select-none">
        <button 
          type="button"
          @click="$emit('close')" 
          class="px-3 py-1.5 text-xs text-gray-400 hover:text-white rounded hover:bg-[#282d37] transition"
        >
          Cancel
        </button>

        <div class="flex items-center gap-2">
          <!-- Save Only -->
          <button 
            type="button"
            @click="saveSession(false)" 
            :disabled="!isValid || saving"
            class="px-3.5 py-1.5 text-xs font-medium text-gray-200 bg-[#282d37] hover:bg-[#353b49] hover:text-white border border-[#3b4252] disabled:opacity-40 disabled:cursor-not-allowed rounded transition shadow-sm flex items-center gap-1.5"
            title="Save configuration without connecting"
          >
            <svg class="w-3.5 h-3.5 text-gray-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 7H5a2 2 0 00-2 2v9a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-3m-1 4l-3 3m0 0l-3-3m3 3V4"/>
            </svg>
            <span>{{ saving ? 'Saving...' : 'Save' }}</span>
          </button>

          <!-- Connect (Save & Connect) -->
          <button 
            type="button"
            @click="saveSession(true)" 
            :disabled="!isValid || saving"
            class="px-4 py-1.5 text-xs font-semibold text-white bg-blue-600 hover:bg-blue-500 disabled:opacity-40 disabled:cursor-not-allowed rounded transition shadow flex items-center gap-1.5"
            title="Save configuration and connect immediately"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M14.752 11.168l-3.197-2.132A1 1 0 0010 9.87v4.263a1 1 0 001.555.832l3.197-2.132a1 1 0 000-1.664z"/>
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M21 12a9 9 0 11-18 0 9 9 0 0118 0z"/>
            </svg>
            <span>Connect</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted } from 'vue'

const props = defineProps({
  session: {
    type: Object,
    default: null
  },
  existingFolders: {
    type: Array,
    default: () => []
  }
})

const emit = defineEmits(['close', 'saved'])

const form = ref({
  id: '',
  name: '',
  folder: 'Default',
  protocol: 'ssh',
  host: '',
  port: 22,
  username: 'root',
  password: '',
  key_content: '',
  passphrase: '',
  initial_command: '',
  strict_host_key_checking: ''
})

const loadedKeyName = ref('')
const keyFileInputRef = ref(null)
const rdpFileInputRef = ref(null)

function handleKeyFileUpload(e) {
  const file = e.target.files[0]
  if (!file) return
  loadedKeyName.value = file.name
  const reader = new FileReader()
  reader.onload = (event) => {
    form.value.key_content = event.target.result
  }
  reader.readAsText(file)
}

function clearKey() {
  form.value.key_content = ''
  form.value.passphrase = ''
  loadedKeyName.value = ''
}

function handleRdpFileImport(e) {
  const file = e.target.files[0]
  if (!file) return
  const reader = new FileReader()
  reader.onload = (event) => {
    const text = event.target.result
    parseRdpFile(text, file.name)
  }
  reader.readAsText(file)
}

function parseRdpFile(text, fileName) {
  const lines = text.split(/\r?\n/)
  let host = ''
  let port = 3389
  let user = ''

  for (const line of lines) {
    const trimmed = line.trim()
    if (trimmed.startsWith('full address:s:')) {
      const addr = trimmed.substring('full address:s:'.length).trim()
      if (addr.includes(':')) {
        const parts = addr.split(':')
        host = parts[0]
        port = parseInt(parts[1], 10) || 3389
      } else {
        host = addr
      }
    } else if (trimmed.startsWith('username:s:')) {
      user = trimmed.substring('username:s:'.length).trim()
    }
  }

  if (host) {
    form.value.host = host
    form.value.port = port
    if (user) form.value.username = user
    if (!form.value.name || form.value.name === 'Web Server Production') {
      form.value.name = fileName.replace(/\.rdp$/i, '') || host
    }
  }
}

function formatBytes(bytes) {
  if (!bytes) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

// Category combobox state & methods
const folderComboboxRef = ref(null)
const isFolderDropdownOpen = ref(false)
const highlightedIndex = ref(-1)
const internalFolders = ref([])

onMounted(async () => {
  if (props.session) {
    form.value = { ...form.value, ...props.session }
  }

  // If existingFolders prop is empty, fetch available categories from sessions API as fallback
  if (!props.existingFolders || props.existingFolders.length === 0) {
    try {
      const res = await fetch('/api/sessions')
      if (res.ok) {
        const data = await res.json()
        const set = new Set(['Default'])
        data.forEach(s => {
          if (s.folder && s.folder.trim()) set.add(s.folder.trim())
        })
        internalFolders.value = Array.from(set)
      }
    } catch {
      // Ignore background network error on fallback
    }
  }

  document.addEventListener('click', handleClickOutside)
})

onUnmounted(() => {
  document.removeEventListener('click', handleClickOutside)
})

function handleClickOutside(event) {
  if (folderComboboxRef.value && !folderComboboxRef.value.contains(event.target)) {
    isFolderDropdownOpen.value = false
  }
}

const allFoldersList = computed(() => {
  const set = new Set(['Default', ...(props.existingFolders || []), ...internalFolders.value])
  return Array.from(set).sort((a, b) => {
    if (a === 'Default') return -1
    if (b === 'Default') return 1
    return a.localeCompare(b)
  })
})

const filteredFolders = computed(() => {
  const query = (form.value.folder || '').trim().toLowerCase()
  if (!query) {
    return allFoldersList.value
  }
  return allFoldersList.value.filter(f => f.toLowerCase().includes(query))
})

const canCreateNewCategory = computed(() => {
  const typed = (form.value.folder || '').trim()
  if (!typed) return false
  return !allFoldersList.value.some(f => f.toLowerCase() === typed.toLowerCase())
})

function openFolderDropdown() {
  isFolderDropdownOpen.value = true
  highlightedIndex.value = 0
}

function closeFolderDropdown() {
  isFolderDropdownOpen.value = false
  highlightedIndex.value = -1
}

function toggleFolderDropdown() {
  isFolderDropdownOpen.value = !isFolderDropdownOpen.value
  if (isFolderDropdownOpen.value) {
    highlightedIndex.value = 0
  }
}

function selectFolder(folder) {
  form.value.folder = folder
  closeFolderDropdown()
}

function navigateFolderDropdown(direction) {
  if (!isFolderDropdownOpen.value) {
    openFolderDropdown()
    return
  }
  const maxItems = filteredFolders.value.length + (canCreateNewCategory.value ? 1 : 0)
  if (maxItems === 0) return
  highlightedIndex.value = (highlightedIndex.value + direction + maxItems) % maxItems
}

function selectHighlightedFolder() {
  if (!isFolderDropdownOpen.value) return
  if (highlightedIndex.value >= 0 && highlightedIndex.value < filteredFolders.value.length) {
    selectFolder(filteredFolders.value[highlightedIndex.value])
  } else if (canCreateNewCategory.value && highlightedIndex.value === filteredFolders.value.length) {
    selectFolder(form.value.folder.trim())
  }
}

const isValid = computed(() => {
  return !!(form.value.name?.trim() && form.value.host?.trim())
})

const saving = ref(false)

async function saveSession(shouldConnect = false) {
  if (!isValid.value || saving.value) return
  saving.value = true

  // Ensure port is an integer
  form.value.port = parseInt(form.value.port, 10) || (form.value.protocol === 'rdp' ? 3389 : 22)

  if (!form.value.id) {
    form.value.id = 'sess-' + Math.random().toString(36).substring(2, 10)
  }

  try {
    const res = await fetch('/api/sessions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(form.value)
    })
    if (res.ok) {
      const saved = await res.json()
      emit('saved', { session: saved, connect: shouldConnect })
      emit('close')
    } else {
      alert('Failed to save session: ' + (await res.text()))
    }
  } catch (err) {
    alert('Save error: ' + err.message)
  } finally {
    saving.value = false
  }
}
</script>
