<template>
  <div 
    v-if="show" 
    class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/70 backdrop-blur-sm select-none"
    @click.self="cancel"
    @keydown.esc="cancel"
  >
    <div 
      class="bg-[#1e222b] border border-[#3b4252] rounded-xl shadow-2xl max-w-md w-full overflow-hidden text-gray-200 animate-in fade-in zoom-in-95 duration-150"
      role="dialog"
      aria-modal="true"
    >
      <!-- Header -->
      <div class="flex items-center justify-between px-5 py-4 border-b border-[#2d3340] bg-[#1a1d24]">
        <div class="flex items-center gap-2.5 text-blue-400 font-semibold text-sm">
          <div class="p-1.5 rounded-lg bg-blue-950/60 border border-blue-700/40 text-blue-400">
            <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 7v10a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-6l-2-2H5a2 2 0 00-2 2z"/>
            </svg>
          </div>
          <span>Move {{ count }} Session{{ count === 1 ? '' : 's' }}</span>
        </div>
        <button 
          @click="cancel" 
          class="text-gray-400 hover:text-white p-1 rounded hover:bg-[#282d37] transition"
        >
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
          </svg>
        </button>
      </div>

      <!-- Body Content -->
      <div class="p-5 space-y-4 text-xs">
        <p class="text-gray-300">
          Select an existing category or enter a new one to move all 
          <strong class="text-white font-semibold">{{ count }}</strong> selected session{{ count === 1 ? '' : 's' }}.
        </p>

        <!-- Quick Select Existing Categories -->
        <div v-if="filteredFolders.length > 0" class="space-y-1.5">
          <label class="text-[11px] font-medium text-gray-400 block">Existing Categories:</label>
          <div class="flex flex-wrap gap-1.5 max-h-24 overflow-y-auto p-1 rounded bg-[#12141a] border border-[#2d3340]">
            <button 
              v-for="folder in filteredFolders" 
              :key="folder"
              type="button"
              @click="targetFolder = folder"
              class="px-2 py-0.5 rounded text-[11px] transition"
              :class="targetFolder === folder 
                ? 'bg-blue-600 text-white font-medium shadow-sm' 
                : 'bg-[#252a36] text-gray-300 hover:bg-[#343b49] hover:text-white'"
            >
              {{ folder }}
            </button>
          </div>
        </div>

        <!-- Target Category Input -->
        <div class="space-y-1.5">
          <label for="bulk-category-input" class="text-[11px] font-medium text-gray-300 block">Destination Category Name:</label>
          <div class="relative">
            <input 
              id="bulk-category-input"
              ref="inputRef"
              v-model="targetFolder" 
              list="bulk-folder-datalist"
              placeholder="e.g. Production, Homelab, Staging..." 
              @keyup.enter="confirm"
              class="w-full bg-[#14171f] border border-[#3b4252] focus:border-blue-500 rounded-lg px-3 py-2 text-xs text-white placeholder-gray-500 outline-none transition"
            />
            <datalist id="bulk-folder-datalist">
              <option v-for="folder in folders" :key="folder" :value="folder"/>
            </datalist>
          </div>
          <span class="text-[11px] text-gray-500 block">
            Leaving this blank will move the sessions to <strong class="text-gray-400">"Default"</strong>.
          </span>
        </div>
      </div>

      <!-- Footer Buttons -->
      <div class="flex items-center justify-end gap-2.5 px-5 py-3.5 border-t border-[#2d3340] bg-[#1a1d24]">
        <button 
          @click="cancel" 
          class="px-3.5 py-1.5 rounded-lg text-xs font-medium text-gray-300 hover:text-white bg-[#282d37] hover:bg-[#343b49] border border-[#3b4252] transition"
        >
          Cancel
        </button>
        <button 
          @click="confirm" 
          class="px-4 py-1.5 rounded-lg text-xs font-semibold text-white bg-blue-600 hover:bg-blue-500 shadow-md shadow-blue-950/50 transition flex items-center gap-1.5"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7"/>
          </svg>
          <span>Move {{ count }} Sessions</span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, nextTick } from 'vue'

const props = defineProps({
  show: Boolean,
  count: {
    type: Number,
    default: 0
  },
  folders: {
    type: Array,
    default: () => []
  }
})

const emit = defineEmits(['close', 'confirm'])

const targetFolder = ref('')
const inputRef = ref(null)

const filteredFolders = computed(() => {
  return props.folders.filter(f => f && f.trim() !== '')
})

watch(() => props.show, (newVal) => {
  if (newVal) {
    targetFolder.value = ''
    nextTick(() => {
      if (inputRef.value) {
        inputRef.value.focus()
      }
    })
  }
})

function cancel() {
  emit('close')
}

function confirm() {
  const chosen = targetFolder.value.trim() || 'Default'
  emit('confirm', chosen)
  emit('close')
}
</script>
