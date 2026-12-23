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
        <div class="flex items-center gap-2.5 text-red-400 font-semibold text-sm">
          <div class="p-1.5 rounded-lg bg-red-950/60 border border-red-700/40 text-red-400">
            <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
            </svg>
          </div>
          <span>{{ mode === 'folder' ? 'Delete Category Folder' : mode === 'batch-sessions' ? 'Delete Multiple Sessions' : 'Delete Session' }}</span>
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
        <!-- Deleting a Session -->
        <template v-if="mode === 'session'">
          <p class="text-gray-300">
            Are you sure you want to delete this saved session?
          </p>

          <div class="p-3 rounded-lg bg-[#14171f] border border-[#2d3340] space-y-1.5 font-mono text-[11px]">
            <div class="flex items-center justify-between">
              <span class="text-gray-400 font-sans font-medium">Session Name:</span>
              <span class="text-white font-semibold">{{ target?.name }}</span>
            </div>
            <div class="flex items-center justify-between">
              <span class="text-gray-400 font-sans font-medium">Destination:</span>
              <span class="text-cyan-400">
                {{ target?.username ? target.username + '@' : '' }}{{ target?.host }}:{{ target?.port }}
              </span>
            </div>
            <div class="flex items-center justify-between">
              <span class="text-gray-400 font-sans font-medium">Folder:</span>
              <span class="text-gray-300">{{ target?.folder || 'Default' }}</span>
            </div>
          </div>

          <!-- Active tab indicator warning -->
          <div 
            v-if="isActive" 
            class="flex items-start gap-2.5 p-3 rounded-lg bg-amber-950/40 border border-amber-600/40 text-amber-200"
          >
            <svg class="w-4 h-4 shrink-0 text-amber-400 mt-0.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"/>
            </svg>
            <div>
              <span class="font-semibold text-amber-300 block">Session currently connected</span>
              <span class="text-[11px] text-amber-200/80">
                This session is active in an open terminal tab. Deleting the saved profile will not disconnect the live tab, but it will be removed from your saved sessions list.
              </span>
            </div>
          </div>
        </template>

        <!-- Deleting a Folder -->
        <template v-else-if="mode === 'folder'">
          <p class="text-gray-300">
            You are deleting the category folder <strong class="text-white font-semibold">"{{ folderName }}"</strong>, which contains <strong class="text-cyan-400">{{ sessionCount }} session{{ sessionCount === 1 ? '' : 's' }}</strong>.
          </p>

          <div v-if="sessionCount > 0" class="space-y-2 pt-1">
            <label class="text-[11px] font-medium text-gray-300 block">What should happen to the sessions inside?</label>
            
            <div 
              @click="deleteSessionsInside = false"
              class="flex items-start gap-3 p-3 rounded-lg border cursor-pointer transition select-none"
              :class="!deleteSessionsInside ? 'bg-blue-950/30 border-blue-500/60 text-white' : 'bg-[#14171f] border-[#2d3340] text-gray-400 hover:border-gray-600'"
            >
              <input 
                type="radio" 
                :checked="!deleteSessionsInside" 
                class="mt-0.5 text-blue-600 focus:ring-0 cursor-pointer"
              />
              <div class="space-y-0.5">
                <span class="font-medium text-xs block text-gray-200">Keep sessions & move to "Default" folder (Recommended)</span>
                <span class="text-[11px] text-gray-400 block">The folder will be deleted, but all {{ sessionCount }} saved sessions will remain accessible under Default.</span>
              </div>
            </div>

            <div 
              @click="deleteSessionsInside = true"
              class="flex items-start gap-3 p-3 rounded-lg border cursor-pointer transition select-none"
              :class="deleteSessionsInside ? 'bg-red-950/30 border-red-500/60 text-white' : 'bg-[#14171f] border-[#2d3340] text-gray-400 hover:border-gray-600'"
            >
              <input 
                type="radio" 
                :checked="deleteSessionsInside" 
                class="mt-0.5 text-red-600 focus:ring-0 cursor-pointer"
              />
              <div class="space-y-0.5">
                <span class="font-medium text-xs block text-red-300">Delete folder and all {{ sessionCount }} sessions permanently</span>
                <span class="text-[11px] text-gray-400 block">Both the category folder and every saved session inside it will be permanently removed.</span>
              </div>
            </div>
          </div>

          <p v-else class="text-gray-400 text-[11px]">
            This folder is currently empty and will be removed from your category list.
          </p>
        </template>

        <!-- Deleting Multiple Sessions -->
        <template v-else-if="mode === 'batch-sessions'">
          <p class="text-gray-300">
            Are you sure you want to permanently delete <strong class="text-red-400 font-semibold">{{ sessionCount }} selected sessions</strong>?
          </p>
          <div class="p-3 rounded-lg bg-red-950/20 border border-red-700/40 text-red-200 text-[11px] space-y-1">
            <span class="font-semibold block text-red-300">Permanent Removal</span>
            <span class="text-red-200/80 block">All {{ sessionCount }} selected session profiles will be permanently removed from your saved inventory.</span>
          </div>
        </template>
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
          class="px-4 py-1.5 rounded-lg text-xs font-semibold text-white bg-red-600 hover:bg-red-500 shadow-md shadow-red-950/50 transition flex items-center gap-1.5"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
          </svg>
          <span>{{ mode === 'folder' ? (deleteSessionsInside ? 'Delete All' : 'Delete Folder') : mode === 'batch-sessions' ? `Delete ${sessionCount} Sessions` : 'Delete Session' }}</span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue'

const props = defineProps({
  show: Boolean,
  mode: {
    type: String, // 'session' | 'folder' | 'batch-sessions'
    default: 'session'
  },
  target: {
    type: [Object, Array],
    default: null
  },
  folderName: {
    type: String,
    default: ''
  },
  sessionCount: {
    type: Number,
    default: 0
  },
  isActive: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits(['close', 'confirm-delete-session', 'confirm-delete-folder', 'confirm-batch-delete'])

const deleteSessionsInside = ref(false)

watch(() => props.show, (newVal) => {
  if (newVal) {
    deleteSessionsInside.value = false
  }
})

function cancel() {
  emit('close')
}

function confirm() {
  if (props.mode === 'session') {
    emit('confirm-delete-session', props.target)
  } else if (props.mode === 'batch-sessions') {
    emit('confirm-batch-delete', props.target)
  } else if (props.mode === 'folder') {
    emit('confirm-delete-folder', {
      name: props.folderName,
      deleteSessions: deleteSessionsInside.value
    })
  }
  emit('close')
}
</script>
