<template>
  <div class="fixed inset-0 z-50 bg-black/75 backdrop-blur-sm flex items-center justify-center p-4">
    <div class="bg-[#1a1d24] border border-[#2e3440] rounded-lg shadow-2xl w-full max-w-xl flex flex-col overflow-hidden animate-in fade-in zoom-in-95 duration-150">
      <!-- Modal Header -->
      <div class="h-12 bg-[#161920] border-b border-[#2e3440] px-4 flex items-center justify-between shrink-0 select-none">
        <div class="flex items-center gap-2">
          <svg class="w-4 h-4 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"/>
          </svg>
          <span class="text-sm font-semibold text-gray-200">Import Sessions & Bookmarks</span>
        </div>
        <button @click="$emit('close')" class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-white rounded transition">
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
          </svg>
        </button>
      </div>

      <!-- Tab Switcher -->
      <div class="flex border-b border-[#2e3440] bg-[#14171d] px-4 pt-2 gap-2 text-xs select-none">
        <button 
          @click="activeTab = 'ssh'" 
          :class="activeTab === 'ssh' ? 'text-blue-400 border-b-2 border-blue-500 font-semibold' : 'text-gray-400 hover:text-gray-200'"
          class="pb-2 px-3 transition flex items-center gap-1.5"
        >
          <span>OpenSSH (~/.ssh/config)</span>
        </button>
        <button 
          @click="activeTab = 'moba'" 
          :class="activeTab === 'moba' ? 'text-blue-400 border-b-2 border-blue-500 font-semibold' : 'text-gray-400 hover:text-gray-200'"
          class="pb-2 px-3 transition flex items-center gap-1.5"
        >
          <span>MobaXterm.ini Bookmarks</span>
        </button>
      </div>

      <!-- Tab Content Area -->
      <div class="p-4 space-y-4">
        <!-- Notice / Instructions -->
        <p class="text-xs text-gray-400">
          <span v-if="activeTab === 'ssh'">
            Upload or paste your local OpenSSH client configuration file (<code class="bg-[#12141a] px-1 py-0.5 rounded text-blue-300">~/.ssh/config</code>). Hosts, HostNames, Users, Ports, and ProxyJump jumps are parsed automatically.
          </span>
          <span v-else>
            Upload or paste your <code class="bg-[#12141a] px-1 py-0.5 rounded text-blue-300">MobaXterm.ini</code> or exported <code class="bg-[#12141a] px-1 py-0.5 rounded text-blue-300">.mxtsessions</code> file. All folders, SSH bookmarks, ports, and usernames are imported.
          </span>
        </p>

        <!-- Drag & Drop / File Input -->
        <div 
          @dragover.prevent="isDragging = true"
          @dragleave.prevent="isDragging = false"
          @drop.prevent="handleFileDrop"
          class="border-2 border-dashed rounded-lg p-5 text-center transition flex flex-col items-center justify-center cursor-pointer"
          :class="isDragging ? 'border-blue-400 bg-blue-950/20' : 'border-[#2e3440] hover:border-[#3b4252] bg-[#12141a]'"
          @click="$refs.fileInputRef.click()"
        >
          <input 
            ref="fileInputRef" 
            type="file" 
            class="hidden" 
            @change="handleFileSelect"
          >
          <svg class="w-8 h-8 text-gray-400 mb-2" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M7 16a4 4 0 01-.88-7.903A5 5 0 1115.9 6L16 6a5 5 0 011 9.9M15 13l-3-3m0 0l-3 3m3-3v12"/>
          </svg>
          <span class="text-xs font-medium text-gray-300">Click to choose file, or drag and drop here</span>
          <span class="text-[10px] text-gray-500 mt-0.5">Supports .txt, .ini, .mxtsessions, or extensionless config</span>
        </div>

        <!-- OR Divider -->
        <div class="flex items-center gap-3">
          <div class="flex-1 h-[1px] bg-[#2e3440]"></div>
          <span class="text-[10px] uppercase font-bold text-gray-500">Or Paste Content</span>
          <div class="flex-1 h-[1px] bg-[#2e3440]"></div>
        </div>

        <!-- Paste Textarea -->
        <div>
          <textarea
            v-model="rawContent"
            rows="6"
            :placeholder="activeTab === 'ssh' ? 'Host prod-web\n  HostName 10.0.0.1\n  User root\n  Port 22' : '[Bookmarks]\nSubRep=Production\nWeb01=#109#0%10.0.0.1%22%root%%-1%-1%'"
            class="w-full bg-[#12141a] border border-[#2e3440] focus:border-blue-500 rounded p-2.5 text-xs font-mono text-gray-200 outline-none resize-none"
          ></textarea>
        </div>

        <!-- Optional SSH Key Attachment -->
        <div class="bg-[#12141a] p-3 rounded-lg border border-[#2e3440] space-y-2">
          <div class="flex items-center justify-between">
            <span class="text-xs font-semibold text-gray-300 flex items-center gap-1.5">
              <svg class="w-3.5 h-3.5 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 7a2 2 0 012 2m4 0a6 6 0 01-7.743 5.743L11 17H9v2H7v2H4a1 1 0 01-1-1v-2.586a1 1 0 01.293-.707l5.964-5.964A6 6 0 1121 9z"/>
              </svg>
              <span>Attach Private Key File (Optional)</span>
            </span>
            <div class="flex items-center gap-2">
              <input ref="keyFileInputRef" type="file" class="hidden" @change="handleKeyFileSelect">
              <button 
                type="button" 
                @click="$refs.keyFileInputRef.click()" 
                class="px-2.5 py-0.5 bg-[#282d37] hover:bg-[#343b49] text-blue-400 border border-[#3b4252] rounded text-[11px] flex items-center gap-1 transition"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"/>
                </svg>
                <span>Browse Key</span>
              </button>
              <button 
                v-if="attachedKeyFile" 
                type="button" 
                @click="attachedKeyFile = null" 
                class="text-[11px] text-red-400 hover:text-red-300"
              >
                Remove
              </button>
            </div>
          </div>
          <div v-if="attachedKeyFile" class="flex items-center justify-between px-2.5 py-1 bg-blue-950/40 border border-blue-700/50 rounded text-xs text-blue-300">
            <span class="truncate flex items-center gap-1.5">
              <span class="w-1.5 h-1.5 rounded-full bg-blue-400"></span>
              {{ attachedKeyFile.name }}
            </span>
            <span class="text-[10px] text-blue-400 font-mono">{{ (attachedKeyFile.size / 1024).toFixed(1) }} KB</span>
          </div>
          <p v-else class="text-[10px] text-gray-500">
            If your imported sessions use an SSH private key (e.g. id_rsa, id_ed25519, .pem), attach it here to associate it automatically.
          </p>
        </div>

        <!-- Result / Error Alert -->
        <div v-if="successMsg" class="p-2.5 bg-emerald-950/50 border border-emerald-600/50 text-emerald-300 rounded text-xs flex items-center gap-2">
          <svg class="w-4 h-4 shrink-0 text-emerald-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7"/>
          </svg>
          <span>{{ successMsg }}</span>
        </div>
        <div v-if="errorMsg" class="p-2.5 bg-red-950/50 border border-red-600/50 text-red-300 rounded text-xs flex items-center gap-2">
          <svg class="w-4 h-4 shrink-0 text-red-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 8v4m0 4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z"/>
          </svg>
          <span>{{ errorMsg }}</span>
        </div>
      </div>

      <!-- Modal Footer -->
      <div class="h-12 bg-[#161920] border-t border-[#2e3440] px-4 flex items-center justify-end gap-2 shrink-0 select-none">
        <button 
          @click="$emit('close')" 
          class="px-3 py-1.5 text-xs text-gray-300 hover:text-white rounded hover:bg-[#282d37] transition"
        >
          Cancel
        </button>
        <button 
          @click="submitImport" 
          :disabled="loading || !rawContent.trim()"
          class="px-4 py-1.5 text-xs font-medium bg-blue-600 hover:bg-blue-500 disabled:bg-blue-900/50 text-white rounded transition shadow flex items-center gap-1.5"
        >
          <span v-if="loading" class="w-3 h-3 rounded-full border-2 border-white border-t-transparent animate-spin"></span>
          <span>Import Sessions</span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref } from 'vue'

const emit = defineEmits(['close', 'imported'])

const activeTab = ref('ssh') // 'ssh' or 'moba'
const rawContent = ref('')
const loading = ref(false)
const isDragging = ref(false)
const successMsg = ref('')
const errorMsg = ref('')
const attachedKeyFile = ref(null)
const keyFileInputRef = ref(null)

function handleKeyFileSelect(e) {
  const file = e.target.files[0]
  if (file) {
    attachedKeyFile.value = file
  }
}

function handleFileSelect(e) {
  const file = e.target.files[0]
  if (file) readFile(file)
}

function handleFileDrop(e) {
  isDragging.value = false
  const file = e.dataTransfer.files[0]
  if (file) readFile(file)
}

function readFile(file) {
  const reader = new FileReader()
  reader.onload = (e) => {
    rawContent.value = e.target.result
  }
  reader.readAsText(file)
}

async function submitImport() {
  if (!rawContent.value.trim()) return
  loading.value = true
  successMsg.value = ''
  errorMsg.value = ''

  const endpoint = activeTab.value === 'ssh' ? '/api/import/sshconfig' : '/api/import/mobaini'

  try {
    let res
    if (attachedKeyFile.value) {
      const formData = new FormData()
      formData.append('file', new Blob([rawContent.value], { type: 'text/plain' }), 'config')
      formData.append('key', attachedKeyFile.value)
      res = await fetch(endpoint, {
        method: 'POST',
        body: formData
      })
    } else {
      res = await fetch(endpoint, {
        method: 'POST',
        headers: { 'Content-Type': 'text/plain' },
        body: rawContent.value
      })
    }
    const data = await res.json()

    if (res.ok) {
      successMsg.value = `Successfully imported ${data.imported_count || 0} sessions!`
      emit('imported')
      setTimeout(() => {
        emit('close')
      }, 1500)
    } else {
      errorMsg.value = data.error || 'Import failed'
    }
  } catch (err) {
    errorMsg.value = 'Network error: ' + err.message
  } finally {
    loading.value = false
  }
}
</script>
