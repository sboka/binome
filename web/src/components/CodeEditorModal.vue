<template>
  <div class="fixed inset-0 z-50 bg-black/70 backdrop-blur-sm flex items-center justify-center p-4">
    <div class="bg-[#1a1d24] border border-[#2e3440] rounded-lg shadow-2xl w-full max-w-5xl h-[85vh] flex flex-col overflow-hidden animate-in fade-in zoom-in-95 duration-150">
      <!-- Editor Header -->
      <div class="h-11 bg-[#161920] border-b border-[#2e3440] px-4 flex items-center justify-between shrink-0 select-none">
        <div class="flex items-center gap-2">
          <svg class="w-4 h-4 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M10 20l4-16m4 4l4 4-4 4M6 16l-4-4 4-4"/>
          </svg>
          <span class="text-xs font-semibold text-gray-200">{{ fileName }}</span>
          <span v-if="isDirty" class="w-2 h-2 rounded-full bg-amber-400" title="Unsaved changes"></span>
          <span class="text-[10px] text-gray-500 font-mono hidden sm:inline">{{ filePath }}</span>
        </div>

        <!-- Header Actions -->
        <div class="flex items-center gap-2">
          <!-- Diff Stats Badge when in Diff Mode -->
          <div v-if="diffMode" class="flex items-center gap-1.5 mr-1 font-mono text-[11px]">
            <span class="px-2 py-0.5 rounded bg-emerald-950/80 text-emerald-400 border border-emerald-600/40 font-bold" title="Lines added">
              +{{ diffData.stats.added }}
            </span>
            <span class="px-2 py-0.5 rounded bg-rose-950/80 text-rose-400 border border-rose-600/40 font-bold" title="Lines deleted">
              -{{ diffData.stats.removed }}
            </span>
            <button 
              v-if="isDirty" 
              @click="revertToOriginal" 
              class="px-2 py-0.5 rounded bg-amber-950/50 hover:bg-amber-900/60 text-amber-300 border border-amber-600/50 text-[10px] font-sans transition ml-1"
              title="Revert working copy to original server content"
            >
              Revert
            </button>
          </div>

          <!-- Diff View Mode Selector (when in diffMode) -->
          <div v-if="diffMode" class="flex items-center bg-[#282d37] p-0.5 rounded border border-[#3b4252] text-[11px] font-medium mr-1">
            <button 
              @click="diffViewType = 'visual'" 
              :class="diffViewType === 'visual' ? 'bg-indigo-600 text-white shadow-sm' : 'text-gray-400 hover:text-gray-200'"
              class="px-2 py-0.5 rounded transition"
              title="Side-by-side color-highlighted diff"
            >
              Visual Diff
            </button>
            <button 
              @click="diffViewType = 'editable'" 
              :class="diffViewType === 'editable' ? 'bg-indigo-600 text-white shadow-sm' : 'text-gray-400 hover:text-gray-200'"
              class="px-2 py-0.5 rounded transition"
              title="Split editor: edit working copy side-by-side with original"
            >
              Edit Copy
            </button>
          </div>

          <!-- Diff View Toggle (MobaDiff) -->
          <button 
            @click="diffMode = !diffMode" 
            :class="diffMode ? 'bg-indigo-600/30 text-indigo-300 border-indigo-500/50' : 'bg-[#282d37] text-gray-300 border-[#3b4252]'"
            class="px-2.5 py-1 text-xs font-medium rounded border transition flex items-center gap-1"
            title="Toggle MobaDiff visual diff view"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 7h12m0 0l-4-4m4 4l-4 4m0 6H4m0 0l4 4m-4-4l4-4"/>
            </svg>
            <span>MobaDiff</span>
          </button>

          <!-- Save Button -->
          <button 
            @click="saveFile" 
            :disabled="saving"
            class="px-3 py-1 text-xs font-medium bg-blue-600 hover:bg-blue-500 disabled:bg-blue-800 text-white rounded transition flex items-center gap-1 shadow-sm"
            title="Save file to remote host (Ctrl+S)"
          >
            <svg v-if="saving" class="w-3 h-3 animate-spin" fill="none" viewBox="0 0 24 24">
              <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
              <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
            </svg>
            <svg v-else class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 7H5a2 2 0 00-2 2v9a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-3m-1 4l-3 3m0 0l-3-3m3 3V4"/>
            </svg>
            <span>{{ saving ? 'Saving...' : 'Save' }}</span>
            <span v-if="!saving" class="hidden sm:inline">(Ctrl+S)</span>
          </button>

          <!-- Close Button -->
          <button 
            @click="handleClose" 
            class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-white rounded transition"
            title="Close Editor"
          >
            <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
            </svg>
          </button>
        </div>
      </div>

      <!-- Editor Body: Standard, Visual Diff, or Split Editable Diff Mode -->
      <div class="flex-1 overflow-hidden relative font-mono text-xs flex">
        <!-- Loading Spinner -->
        <div v-if="loading" class="absolute inset-0 bg-[#1a1d24] flex items-center justify-center z-10 text-gray-400 gap-2">
          <span class="w-4 h-4 rounded-full border-2 border-blue-500 border-t-transparent animate-spin"></span>
          <span>Loading file contents...</span>
        </div>

        <!-- MobaDiff: Visual Side-by-Side Highlighted Diff -->
        <div v-if="diffMode && diffViewType === 'visual'" class="w-full h-full flex divide-x divide-[#2e3440] bg-[#12141a] overflow-hidden">
          <!-- Left: Original Version -->
          <div class="w-1/2 flex flex-col h-full overflow-hidden">
            <div class="bg-[#1a1d24] px-3 py-1.5 text-[10px] font-bold text-gray-400 border-b border-[#2e3440] uppercase tracking-wider flex items-center justify-between">
              <span>Original on Remote Server</span>
              <span class="text-rose-400 font-mono">{{ diffData.stats.removed }} removed</span>
            </div>
            <div class="flex-1 overflow-auto p-2 font-mono text-xs leading-5">
              <div 
                v-for="(row, idx) in diffData.lines" 
                :key="'left-' + idx"
                class="flex items-center min-h-[20px]"
                :class="{
                  'bg-rose-950/40 text-rose-200 border-l-2 border-rose-500': row.type === 'removed',
                  'opacity-30 bg-[#161920]/40': row.type === 'added',
                  'text-gray-400': row.type === 'same'
                }"
              >
                <span class="w-8 select-none text-right pr-2 text-[10px] text-gray-600 shrink-0 font-mono">
                  {{ row.oldNum || '' }}
                </span>
                <span class="w-4 select-none text-center text-[10px] shrink-0 font-bold" :class="row.type === 'removed' ? 'text-rose-400' : 'text-transparent'">
                  {{ row.type === 'removed' ? '-' : '' }}
                </span>
                <pre class="flex-1 whitespace-pre truncate font-mono select-text">{{ row.type === 'added' ? '' : row.oldText }}</pre>
              </div>
            </div>
          </div>

          <!-- Right: Working Copy Version -->
          <div class="w-1/2 flex flex-col h-full overflow-hidden">
            <div class="bg-[#1a1d24] px-3 py-1.5 text-[10px] font-bold text-blue-400 border-b border-[#2e3440] uppercase tracking-wider flex items-center justify-between">
              <span>Working Copy (Current)</span>
              <div class="flex items-center gap-2">
                <span class="text-emerald-400 font-mono">{{ diffData.stats.added }} added</span>
                <button 
                  @click="diffViewType = 'editable'" 
                  class="px-2 py-0.5 bg-blue-600 hover:bg-blue-500 text-white rounded text-[10px] font-sans font-medium transition"
                >
                  Edit Copy
                </button>
              </div>
            </div>
            <div class="flex-1 overflow-auto p-2 font-mono text-xs leading-5">
              <div 
                v-for="(row, idx) in diffData.lines" 
                :key="'right-' + idx"
                class="flex items-center min-h-[20px]"
                :class="{
                  'bg-emerald-950/40 text-emerald-200 border-l-2 border-emerald-500': row.type === 'added',
                  'opacity-30 bg-[#161920]/40': row.type === 'removed',
                  'text-gray-300': row.type === 'same'
                }"
              >
                <span class="w-8 select-none text-right pr-2 text-[10px] text-gray-600 shrink-0 font-mono">
                  {{ row.newNum || '' }}
                </span>
                <span class="w-4 select-none text-center text-[10px] shrink-0 font-bold" :class="row.type === 'added' ? 'text-emerald-400' : 'text-transparent'">
                  {{ row.type === 'added' ? '+' : '' }}
                </span>
                <pre class="flex-1 whitespace-pre truncate font-mono select-text">{{ row.type === 'removed' ? '' : row.newText }}</pre>
              </div>
            </div>
          </div>
        </div>

        <!-- MobaDiff: Editable Split Editor (Original Left, Editable Working Copy Right) -->
        <div v-else-if="diffMode && diffViewType === 'editable'" class="w-full h-full flex divide-x divide-[#2e3440] bg-[#12141a] overflow-hidden">
          <!-- Left: Original Version (Read-only Reference) -->
          <div class="w-1/2 flex flex-col h-full overflow-hidden bg-[#161920]/60">
            <div class="bg-[#1a1d24] px-3 py-1.5 text-[10px] font-bold text-gray-400 border-b border-[#2e3440] uppercase tracking-wider flex items-center justify-between">
              <span>Original on Server (Reference)</span>
              <span class="text-[10px] text-gray-500 font-mono">Read-Only</span>
            </div>
            <div class="flex-1 overflow-auto flex">
              <!-- Line Numbers -->
              <div class="w-10 bg-[#14161d] border-r border-[#2e3440] text-gray-600 select-none py-3 text-right pr-2 text-xs leading-5 font-mono">
                <div v-for="line in originalLineCount" :key="line">{{ line }}</div>
              </div>
              <pre class="flex-1 p-3 overflow-auto text-gray-400 select-text leading-5 whitespace-pre font-mono">{{ originalContent }}</pre>
            </div>
          </div>

          <!-- Right: Live Editable Working Copy -->
          <div class="w-1/2 flex flex-col h-full overflow-hidden">
            <div class="bg-[#1a1d24] px-3 py-1.5 text-[10px] font-bold text-blue-400 border-b border-[#2e3440] uppercase tracking-wider flex items-center justify-between">
              <div class="flex items-center gap-2">
                <span>Working Copy (Editable)</span>
                <span v-if="isDirty" class="w-2 h-2 rounded-full bg-amber-400 animate-pulse" title="Unsaved changes"></span>
              </div>
              <div class="flex items-center gap-2">
                <span class="text-[10px] text-gray-400 font-mono">Type to edit & live diff</span>
                <button 
                  @click="diffViewType = 'visual'" 
                  class="px-2 py-0.5 bg-[#282d37] hover:bg-[#343b49] text-gray-300 rounded text-[10px] font-sans border border-[#3b4252] transition"
                >
                  View Diff
                </button>
              </div>
            </div>
            <div class="flex-1 flex overflow-hidden">
              <!-- Line Numbers -->
              <div class="w-10 bg-[#161920] border-r border-[#2e3440] text-gray-600 select-none py-3 text-right pr-2 text-xs leading-5 font-mono overflow-hidden">
                <div v-for="line in lineCount" :key="line">{{ line }}</div>
              </div>
              <!-- Textarea Code Input -->
              <textarea
                ref="textareaRef"
                v-model="content"
                @input="isDirty = true"
                @keydown="handleKeyDown"
                class="flex-1 w-full h-full bg-transparent text-gray-100 p-3 outline-none resize-none font-mono text-xs leading-5 tab-size-4 border-none"
                spellcheck="false"
                autocomplete="off"
                autocorrect="off"
                autocapitalize="off"
                placeholder="Edit file contents..."
              ></textarea>
            </div>
          </div>
        </div>

        <!-- Standard Single Editor Mode with Line Numbers -->
        <div v-else class="w-full h-full flex bg-[#12141a]">
          <!-- Line Numbers Gutter -->
          <div class="w-12 bg-[#161920] border-r border-[#2e3440] text-gray-600 select-none py-3 text-right pr-2 text-xs leading-5 font-mono overflow-hidden">
            <div v-for="line in lineCount" :key="line">{{ line }}</div>
          </div>

          <!-- Textarea Code Input -->
          <textarea
            ref="textareaRef"
            v-model="content"
            @input="isDirty = true"
            @keydown="handleKeyDown"
            class="flex-1 w-full h-full bg-transparent text-gray-100 p-3 outline-none resize-none font-mono text-xs leading-5 tab-size-4 border-none"
            spellcheck="false"
            autocomplete="off"
            autocorrect="off"
            autocapitalize="off"
          ></textarea>
        </div>
      </div>

      <!-- Editor Footer Status -->
      <div class="h-6 bg-[#161920] border-t border-[#2e3440] px-4 flex items-center justify-between text-[11px] text-gray-500 font-mono select-none shrink-0">
        <div class="flex items-center gap-3">
          <span>Lines: {{ lineCount }}</span>
          <span>Size: {{ content.length }} chars</span>
          <span v-if="saveToast" class="text-emerald-400 font-sans font-medium animate-pulse">{{ saveToast }}</span>
        </div>
        <div class="flex items-center gap-3">
          <span>UTF-8</span>
          <span class="text-blue-400 uppercase">{{ getLanguage(fileName) }}</span>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'

const props = defineProps({
  connId: {
    type: String,
    required: true
  },
  filePath: {
    type: String,
    required: true
  },
  fileName: {
    type: String,
    required: true
  }
})

const emit = defineEmits(['close'])

const content = ref('')
const originalContent = ref('')
const loading = ref(true)
const saving = ref(false)
const isDirty = ref(false)
const diffMode = ref(false)
const diffViewType = ref('visual') // 'visual' or 'editable'
const saveToast = ref('')
const textareaRef = ref(null)

const lineCount = computed(() => {
  return content.value.split('\n').length
})

const originalLineCount = computed(() => {
  return originalContent.value.split('\n').length
})

// MobaDiff LCS Diff Algorithm
const diffData = computed(() => {
  return computeDiff(originalContent.value, content.value)
})

function revertToOriginal() {
  if (confirm('Revert all changes and restore original remote file content?')) {
    content.value = originalContent.value
    isDirty.value = false
  }
}

function computeDiff(oldStr, newStr) {
  const oldLines = oldStr ? oldStr.split('\n') : []
  const newLines = newStr ? newStr.split('\n') : []

  if (oldStr === newStr) {
    return {
      lines: oldLines.map((line, idx) => ({
        type: 'same',
        oldNum: idx + 1,
        newNum: idx + 1,
        oldText: line,
        newText: line
      })),
      stats: { added: 0, removed: 0, modified: 0 }
    }
  }

  const N = oldLines.length
  const M = newLines.length
  if (N > 1500 || M > 1500) {
    return {
      lines: [
        ...oldLines.map((l, i) => ({ type: 'removed', oldNum: i + 1, newNum: null, oldText: l, newText: '' })),
        ...newLines.map((l, i) => ({ type: 'added', oldNum: null, newNum: i + 1, oldText: '', newText: l }))
      ],
      stats: { added: M, removed: N, modified: 0 }
    }
  }

  const dp = Array.from({ length: N + 1 }, () => new Int32Array(M + 1))
  for (let i = 0; i < N; i++) {
    for (let j = 0; j < M; j++) {
      if (oldLines[i] === newLines[j]) {
        dp[i + 1][j + 1] = dp[i][j] + 1
      } else {
        dp[i + 1][j + 1] = Math.max(dp[i + 1][j], dp[i][j + 1])
      }
    }
  }

  let i = N, j = M
  const result = []
  let added = 0
  let removed = 0

  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && oldLines[i - 1] === newLines[j - 1]) {
      result.unshift({
        type: 'same',
        oldNum: i,
        newNum: j,
        oldText: oldLines[i - 1],
        newText: newLines[j - 1]
      })
      i--
      j--
    } else if (j > 0 && (i === 0 || dp[i][j - 1] >= dp[i - 1][j])) {
      result.unshift({
        type: 'added',
        oldNum: null,
        newNum: j,
        oldText: '',
        newText: newLines[j - 1]
      })
      added++
      j--
    } else if (i > 0 && (j === 0 || dp[i][j - 1] < dp[i - 1][j])) {
      result.unshift({
        type: 'removed',
        oldNum: i,
        newNum: null,
        oldText: oldLines[i - 1],
        newText: ''
      })
      removed++
      i--
    }
  }

  return {
    lines: result,
    stats: { added, removed, modified: Math.min(added, removed) }
  }
}

onMounted(() => {
  loadFile()
  window.addEventListener('keydown', onGlobalKeyDown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeyDown)
})

function onGlobalKeyDown(e) {
  if ((e.ctrlKey || e.metaKey) && e.key === 's') {
    e.preventDefault()
    saveFile()
  } else if (e.key === 'Escape') {
    handleClose()
  }
}

// Handle Tab key inside editor
function handleKeyDown(e) {
  if (e.key === 'Tab') {
    e.preventDefault()
    const textarea = textareaRef.value
    const start = textarea.selectionStart
    const end = textarea.selectionEnd
    const spaces = '  '

    content.value = content.value.substring(0, start) + spaces + content.value.substring(end)
    setTimeout(() => {
      textarea.selectionStart = textarea.selectionEnd = start + spaces.length
    }, 0)
    isDirty.value = true
  }
}

async function loadFile() {
  loading.value = true
  try {
    const res = await fetch(`/api/sftp/read?conn_id=${encodeURIComponent(props.connId)}&path=${encodeURIComponent(props.filePath)}`)
    if (res.ok) {
      const text = await res.text()
      content.value = text
      originalContent.value = text
      isDirty.value = false
    } else {
      console.error('Failed to load file', await res.text())
    }
  } catch (err) {
    console.error('File load error:', err)
  } finally {
    loading.value = false
    setTimeout(() => {
      if (textareaRef.value) {
        textareaRef.value.focus()
      }
    }, 50)
  }
}

async function saveFile() {
  saving.value = true
  saveToast.value = ''
  try {
    const res = await fetch(`/api/sftp/write?conn_id=${encodeURIComponent(props.connId)}&path=${encodeURIComponent(props.filePath)}`, {
      method: 'POST',
      body: content.value
    })
    if (res.ok) {
      isDirty.value = false
      originalContent.value = content.value
      saveToast.value = 'Saved to remote host!'
      setTimeout(() => {
        saveToast.value = ''
      }, 3000)
    } else {
      alert('Save failed: ' + (await res.text()))
    }
  } catch (err) {
    alert('Save error: ' + err.message)
  } finally {
    saving.value = false
  }
}

function handleClose() {
  if (isDirty.value) {
    if (!confirm('You have unsaved changes. Are you sure you want to close?')) {
      return
    }
  }
  emit('close')
}

function getLanguage(filename) {
  const ext = filename.split('.').pop().toLowerCase()
  const map = {
    sh: 'Bash',
    bash: 'Bash',
    py: 'Python',
    js: 'JavaScript',
    ts: 'TypeScript',
    json: 'JSON',
    yaml: 'YAML',
    yml: 'YAML',
    ini: 'INI / Conf',
    conf: 'Config',
    c: 'C / C++',
    cpp: 'C++',
    go: 'Go',
    md: 'Markdown',
    html: 'HTML',
    css: 'CSS',
    sql: 'SQL'
  }
  return map[ext] || ext || 'Plain Text'
}
</script>
