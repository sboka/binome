<template>
  <div class="fixed inset-0 z-50 bg-black/75 backdrop-blur-sm flex items-center justify-center p-4 select-none">
    <div class="bg-[#1a1d24] border border-[#2e3440] rounded-xl shadow-2xl w-full max-w-2xl flex flex-col overflow-hidden max-h-[85vh] animate-in fade-in zoom-in-95 duration-150">
      <!-- Modal Header -->
      <div class="h-12 bg-[#161920] border-b border-[#2e3440] px-4 flex items-center justify-between shrink-0">
        <div class="flex items-center gap-2">
          <div class="w-6 h-6 rounded bg-blue-600/20 text-blue-400 border border-blue-500/30 flex items-center justify-center">
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m4-4l-4 4m0 0l-4-4m4 4V4"/>
            </svg>
          </div>
          <span class="text-sm font-semibold text-gray-200">Export Sessions &amp; Config</span>
        </div>
        <button @click="$emit('close')" class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-white rounded transition">
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
          </svg>
        </button>
      </div>

      <!-- Format Switcher Tabs -->
      <div class="flex border-b border-[#2e3440] bg-[#14171d] px-4 pt-2 gap-2 text-xs">
        <button 
          @click="selectedFormat = 'ssh'" 
          :class="selectedFormat === 'ssh' ? 'text-blue-400 border-b-2 border-blue-500 font-semibold bg-[#1a1d24]' : 'text-gray-400 hover:text-gray-200'"
          class="pb-2 px-3 transition flex items-center gap-1.5 rounded-t"
        >
          <span>OpenSSH (~/.ssh/config)</span>
        </button>
        <button 
          @click="selectedFormat = 'moba'" 
          :class="selectedFormat === 'moba' ? 'text-blue-400 border-b-2 border-blue-500 font-semibold bg-[#1a1d24]' : 'text-gray-400 hover:text-gray-200'"
          class="pb-2 px-3 transition flex items-center gap-1.5 rounded-t"
        >
          <span>MobaXterm (.mxtsessions)</span>
        </button>
        <button 
          @click="selectedFormat = 'json'" 
          :class="selectedFormat === 'json' ? 'text-blue-400 border-b-2 border-blue-500 font-semibold bg-[#1a1d24]' : 'text-gray-400 hover:text-gray-200'"
          class="pb-2 px-3 transition flex items-center gap-1.5 rounded-t"
        >
          <span>JSON Backup</span>
        </button>
      </div>

      <!-- Controls & Filter Area -->
      <div class="p-4 space-y-4 overflow-y-auto flex-1 select-text">
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
          <!-- Folder Filter -->
          <div>
            <label class="block text-gray-400 mb-1 font-medium">Folder Scope</label>
            <select 
              v-model="selectedFolder" 
              class="w-full bg-[#12141a] border border-[#2e3440] rounded px-2.5 py-1.5 text-gray-200 outline-none focus:border-blue-500 transition"
            >
              <option value="">All Sessions ({{ sessions.length }} total)</option>
              <option v-for="f in availableFolders" :key="f" :value="f">
                Folder: {{ f }}
              </option>
            </select>
          </div>

          <!-- Security Checkbox -->
          <div class="flex items-center pt-5">
            <label class="flex items-center gap-2 cursor-pointer text-gray-300">
              <input 
                type="checkbox" 
                v-model="stripKeys" 
                class="rounded bg-[#12141a] border-[#2e3440] text-blue-600 focus:ring-0 w-4 h-4 cursor-pointer"
              />
              <span>Strip passwords &amp; private keys</span>
            </label>
          </div>
        </div>

        <!-- Format Description -->
        <p class="text-xs text-gray-400">
          <span v-if="selectedFormat === 'ssh'">
            Exports sessions into OpenSSH client configuration format compatible with <code class="bg-[#12141a] px-1 py-0.5 rounded text-blue-300">~/.ssh/config</code>. Non-SSH sessions are omitted.
          </span>
          <span v-else-if="selectedFormat === 'moba'">
            Exports sessions into desktop MobaXterm bookmark format (<code class="bg-[#12141a] px-1 py-0.5 rounded text-blue-300">.mxtsessions</code> or <code class="bg-[#12141a] px-1 py-0.5 rounded text-blue-300">MobaXterm.ini</code>) preserving folder hierarchies.
          </span>
          <span v-else>
            Exports all session data, tags, themes, and folder hierarchy into a complete, portable JSON backup snapshot.
          </span>
        </p>

        <!-- Live Preview Area -->
        <div class="rounded-lg bg-[#12141a] border border-[#2e3440] overflow-hidden flex flex-col">
          <div class="px-3 py-1.5 bg-[#161920] border-b border-[#2e3440] flex items-center justify-between text-[11px] text-gray-400">
            <span>Preview: {{ previewFilename }}</span>
            <span v-if="loadingPreview" class="text-blue-400 animate-pulse">Generating preview...</span>
          </div>
          <pre class="p-3 text-[11px] font-mono text-gray-300 overflow-x-auto max-h-56 leading-relaxed select-text">{{ previewContent || 'No matching sessions to export.' }}</pre>
        </div>
      </div>

      <!-- Footer Actions -->
      <div class="h-14 bg-[#161920] border-t border-[#2e3440] px-4 flex items-center justify-between shrink-0">
        <button 
          @click="copyToClipboard" 
          :disabled="!previewContent"
          class="flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded border border-[#3b4252] bg-[#282d37] hover:bg-[#343b49] text-gray-200 transition disabled:opacity-50"
        >
          <svg class="w-3.5 h-3.5 text-gray-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 5H6a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2v-1M8 5a2 2 0 002 2h2a2 2 0 002-2M8 5a2 2 0 012-2h2a2 2 0 012 2m0 0h2a2 2 0 012 2v3m2 4H10m0 0l3-3m-3 3l3 3"/>
          </svg>
          <span>{{ copied ? 'Copied to Clipboard!' : 'Copy to Clipboard' }}</span>
        </button>

        <div class="flex items-center gap-2">
          <button 
            @click="$emit('close')" 
            class="px-3 py-1.5 text-xs text-gray-400 hover:text-white transition"
          >
            Close
          </button>
          <button 
            @click="downloadExport" 
            :disabled="!previewContent"
            class="flex items-center gap-1.5 px-4 py-1.5 text-xs font-medium bg-blue-600 hover:bg-blue-500 text-white rounded transition shadow disabled:opacity-50"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m4-4l-4 4m0 0l-4-4m4 4V4"/>
            </svg>
            <span>Download {{ previewFilename }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted } from 'vue'

const props = defineProps({
  sessions: {
    type: Array,
    default: () => []
  },
  availableFolders: {
    type: Array,
    default: () => []
  }
})

const emit = defineEmits(['close'])

const selectedFormat = ref('ssh')
const selectedFolder = ref('')
const stripKeys = ref(true)
const previewContent = ref('')
const loadingPreview = ref(false)
const copied = ref(false)

const previewFilename = computed(() => {
  if (selectedFormat.value === 'ssh') {
    return selectedFolder.value ? `config_${selectedFolder.value.replace(/\//g, '_')}` : 'config'
  } else if (selectedFormat.value === 'moba') {
    return selectedFolder.value ? `binome_${selectedFolder.value.replace(/\//g, '_')}.mxtsessions` : 'binome_sessions.mxtsessions'
  } else {
    return 'binome_backup.json'
  }
})

async function fetchPreview() {
  loadingPreview.value = true
  try {
    const endpoint = selectedFormat.value === 'ssh' 
      ? '/api/export/sshconfig' 
      : selectedFormat.value === 'moba' 
        ? '/api/export/mobaini' 
        : '/api/export/json'

    const params = new URLSearchParams()
    if (selectedFolder.value) {
      params.set('folder', selectedFolder.value)
    }
    params.set('strip_keys', stripKeys.value ? 'true' : 'false')

    const res = await fetch(`${endpoint}?${params.toString()}`)
    if (res.ok) {
      previewContent.value = await res.text()
    } else {
      previewContent.value = 'Failed to generate preview from server.'
    }
  } catch (err) {
    previewContent.value = `Error loading export: ${err.message}`
  } finally {
    loadingPreview.value = false
  }
}

watch([selectedFormat, selectedFolder, stripKeys], () => {
  fetchPreview()
})

onMounted(() => {
  fetchPreview()
})

async function copyToClipboard() {
  if (!previewContent.value) return
  try {
    await navigator.clipboard.writeText(previewContent.value)
    copied.value = true
    setTimeout(() => {
      copied.value = false
    }, 2500)
  } catch (err) {
    console.error('Copy failed:', err)
  }
}

function downloadExport() {
  if (!previewContent.value) return

  const mimeType = selectedFormat.value === 'json' ? 'application/json' : 'text/plain'
  const blob = new Blob([previewContent.value], { type: mimeType })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = previewFilename.value
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}
</script>
