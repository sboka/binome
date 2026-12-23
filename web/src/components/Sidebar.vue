<template>
  <aside class="w-64 bg-[#1a1d24] border-r border-[#2e3440] flex flex-col shrink-0 select-none overflow-hidden h-full">
    <!-- Sidebar Header & Search -->
    <div class="p-3 border-b border-[#2e3440] space-y-2">
      <div class="flex items-center justify-between">
        <span class="text-xs font-bold uppercase tracking-wider text-gray-400">User Sessions</span>
        <div class="flex items-center gap-1">
          <button 
            @click="$emit('open-session-modal')" 
            class="p-1 hover:bg-[#282d37] text-gray-300 hover:text-white rounded transition"
            title="Add New Session"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/>
            </svg>
          </button>
          <button 
            @click="$emit('open-import-modal')" 
            class="p-1 hover:bg-[#282d37] text-gray-300 hover:text-blue-400 rounded transition"
            title="Import Sessions"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"/>
            </svg>
          </button>
          <button 
            @click="refreshSessions" 
            class="p-1 hover:bg-[#282d37] text-gray-300 hover:text-white rounded transition"
            title="Refresh Sessions"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"/>
            </svg>
          </button>
          <!-- Select Mode Toggle Button -->
          <button 
            @click="toggleSelectMode" 
            :class="selectMode ? 'bg-blue-600/30 text-blue-400 border border-blue-500/50' : 'text-gray-300 hover:text-white hover:bg-[#282d37]'"
            class="p-1 rounded transition"
            :title="selectMode ? 'Exit Selection Mode' : 'Bulk Select Sessions'"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2m-6 9l2 2 4-4"/>
            </svg>
          </button>
          <div class="h-3 w-[1px] bg-[#2e3440] mx-0.5"></div>
          <button 
            @click="$emit('collapse')" 
            class="p-1 hover:bg-[#282d37] text-gray-400 hover:text-blue-400 rounded transition"
            title="Collapse Sidebar"
          >
            <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 19l-7-7 7-7"/>
            </svg>
          </button>
        </div>
      </div>

      <!-- Search Input -->
      <div class="flex items-center bg-[#12141a] border border-[#2e3440] rounded px-2 py-1 text-xs focus-within:border-blue-500">
        <svg class="w-3 h-3 text-gray-500 mr-1.5 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z"/>
        </svg>
        <input 
          v-model="searchQuery" 
          placeholder="Filter sessions..." 
          class="bg-transparent border-none outline-none text-gray-200 placeholder-gray-500 w-full text-xs"
        />
        <button v-if="searchQuery" @click="searchQuery = ''" class="text-gray-500 hover:text-gray-300">
          <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
          </svg>
        </button>
      </div>

      <!-- Quick Filter Selection Prompt when in Select Mode -->
      <div v-if="selectMode && searchQuery && totalFilteredSessionsCount > 0" class="flex items-center justify-between bg-blue-950/40 border border-blue-800/50 rounded px-2 py-1 text-[11px] text-blue-200">
        <span>{{ totalFilteredSessionsCount }} matching</span>
        <button 
          @click="selectAllFilteredSessions" 
          class="text-xs font-semibold text-blue-400 hover:text-blue-300 hover:underline"
        >
          Select All
        </button>
      </div>
    </div>

    <!-- Tree / List of Sessions -->
    <div class="flex-1 overflow-y-auto p-2 space-y-1">
      <div v-if="filteredFolders.length === 0" class="text-center py-8 text-xs text-gray-500 space-y-2">
        <p>No sessions found.</p>
        <button 
          @click="$emit('open-import-modal')" 
          class="text-blue-400 hover:underline text-xs"
        >
          Import ~/.ssh/config or MobaXterm.ini
        </button>
      </div>

      <!-- Folder Groupings -->
      <div 
        v-for="folder in filteredFolders" 
        :key="folder.name" 
        class="space-y-0.5 rounded transition"
        :class="{
          'border-t-2 border-blue-500': dropTargetFolder === folder.name && dropTargetFolderPosition === 'before',
          'border-b-2 border-blue-500': dropTargetFolder === folder.name && dropTargetFolderPosition === 'after'
        }"
      >
        <!-- Folder Header Row -->
        <div 
          draggable="true"
          @dragstart="onFolderDragStart($event, folder.name)"
          @dragover.prevent="onFolderDragOver($event, folder.name)"
          @dragleave="onFolderDragLeave($event, folder.name)"
          @drop="onFolderDrop($event, folder.name)"
          @click="toggleFolder(folder.name)" 
          class="group/folder flex items-center gap-1.5 px-2 py-1.5 rounded text-xs font-medium text-gray-400 hover:text-gray-200 hover:bg-[#282d37] cursor-pointer transition select-none"
          :class="{
            'bg-blue-900/30 border border-blue-500/50 text-blue-200': dropTargetFolder === folder.name && draggedType === 'session'
          }"
        >
          <!-- Folder Checkbox (Select Mode) -->
          <div v-if="selectMode" class="flex items-center shrink-0 mr-0.5" @click.stop>
            <input 
              type="checkbox" 
              :checked="isFolderFullySelected(folder)"
              :indeterminate.prop="isFolderPartiallySelected(folder)"
              @change="toggleFolderSelection(folder)"
              class="w-3.5 h-3.5 rounded bg-[#12141a] border-[#3b4252] text-blue-500 focus:ring-0 focus:ring-offset-0 cursor-pointer"
              title="Select all in category"
            />
          </div>

          <!-- Drag Handle Indicator (Normal Mode) -->
          <span v-else class="opacity-0 group-hover/folder:opacity-60 cursor-grab text-gray-500 hover:text-gray-300 mr-0.5" title="Drag to re-order category">
            <svg class="w-3 h-3" fill="currentColor" viewBox="0 0 20 20">
              <path d="M7 2a2 2 0 10.001 4.001A2 2 0 007 2zm0 6a2 2 0 10.001 4.001A2 2 0 007 8zm0 6a2 2 0 10.001 4.001A2 2 0 007 14zm6-12a2 2 0 10.001 4.001A2 2 0 0013 2zm0 6a2 2 0 10.001 4.001A2 2 0 0013 8zm0 6a2 2 0 10.001 4.001A2 2 0 0013 14z"/>
            </svg>
          </span>

          <!-- Collapse Arrow -->
          <svg 
            class="w-3.5 h-3.5 transition-transform shrink-0" 
            :class="collapsedFolders[folder.name] ? '-rotate-90' : ''" 
            fill="none" stroke="currentColor" viewBox="0 0 24 24"
          >
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7"/>
          </svg>

          <!-- Folder Icon -->
          <svg class="w-3.5 h-3.5 text-yellow-500 shrink-0" fill="currentColor" viewBox="0 0 20 20">
            <path d="M2 6a2 2 0 012-2h5l2 2h5a2 2 0 012 2v6a2 2 0 01-2 2H4a2 2 0 01-2-2V6z"/>
          </svg>

          <!-- Inline Rename Mode -->
          <div v-if="editingFolderName === folder.name" class="flex items-center gap-1 flex-1 min-w-0" @click.stop>
            <input 
              ref="folderInputRef"
              v-model="editingFolderNewName" 
              @keyup.enter="saveFolderRename(folder.name)" 
              @keyup.esc="cancelFolderRename" 
              class="bg-[#12141a] border border-blue-500 rounded px-1.5 py-0.5 text-xs text-white outline-none w-full font-sans"
            />
            <button @click.stop="saveFolderRename(folder.name)" class="p-0.5 hover:text-green-400 text-gray-400" title="Save name">
              <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7"/>
              </svg>
            </button>
            <button @click.stop="cancelFolderRename" class="p-0.5 hover:text-red-400 text-gray-400" title="Cancel">
              <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
              </svg>
            </button>
          </div>

          <!-- Standard Folder Title Mode -->
          <div 
            v-else 
            class="flex items-center gap-1.5 flex-1 min-w-0"
            @contextmenu.prevent="openFolderContextMenu($event, folder)"
          >
            <span class="truncate flex-1">{{ folder.name || 'Default' }}</span>
            
            <!-- Folder Actions Group (Visible on Hover) -->
            <div class="opacity-0 group-hover/folder:opacity-100 flex items-center gap-0.5 transition">
              <!-- New Session in Folder Button -->
              <button 
                @click.stop="newSessionInFolder(folder.name)" 
                class="p-0.5 hover:text-green-400 text-gray-500 rounded transition"
                title="New Session in this folder"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/>
                </svg>
              </button>

              <!-- Rename Folder Button -->
              <button 
                @click.stop="startFolderRename(folder.name)" 
                class="p-0.5 hover:text-blue-400 text-gray-500 rounded transition"
                title="Rename Category Folder"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15.232 5.232l3.536 3.536m-2.036-5.036a2.5 2.5 0 113.536 3.536L6.5 21.036H3v-3.572L16.732 3.732z"/>
                </svg>
              </button>

              <!-- Delete Folder Button -->
              <button 
                @click.stop="requestDeleteFolder(folder.name, folder.sessions.length)" 
                class="p-0.5 hover:text-red-400 text-gray-500 rounded transition"
                title="Delete Category Folder"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
                </svg>
              </button>
            </div>

            <span class="text-[10px] text-gray-500">{{ folder.sessions.length }}</span>
          </div>
        </div>

        <!-- Sessions in Folder -->
        <div v-show="!collapsedFolders[folder.name]" class="pl-3 space-y-0.5">
          <div 
            v-for="sess in folder.sessions" 
            :key="sess.id"
            :draggable="!selectMode"
            @dragstart="!selectMode && onSessionDragStart($event, sess, folder.name)"
            @dragover.prevent="!selectMode && onSessionDragOver($event, sess, folder.name)"
            @dragleave="!selectMode && onSessionDragLeave($event, sess)"
            @drop="!selectMode && onSessionDrop($event, sess, folder.name)"
            @dblclick="!selectMode && $emit('connect-session', sess)"
            @contextmenu.prevent="!selectMode && openSessionContextMenu($event, sess)"
            @click="selectMode ? toggleSessionSelection(sess.id) : null"
            class="group flex flex-col px-2 py-1.5 rounded text-xs text-gray-300 hover:bg-[#282d37] hover:text-white cursor-pointer transition border select-none"
            :class="{
              'border-t-2 border-blue-400': dropTargetSessionId === sess.id && dropTargetSessionPosition === 'before',
              'border-b-2 border-blue-400': dropTargetSessionId === sess.id && dropTargetSessionPosition === 'after',
              'opacity-40': draggedType === 'session' && draggedSession?.id === sess.id,
              'bg-blue-950/40 border-blue-500/60 text-blue-100': selectMode && isSessionSelected(sess.id),
              'border-transparent hover:border-[#3b4252]': !selectMode || !isSessionSelected(sess.id)
            }"
          >
            <!-- Session Main Info Row (Full Width for Name and Host) -->
            <div class="flex items-center gap-1.5 w-full min-w-0" @click="!selectMode && $emit('connect-session', sess)">
              <!-- Session Checkbox (Select Mode) -->
              <div v-if="selectMode" class="flex items-center shrink-0 mr-0.5" @click.stop>
                <input 
                  type="checkbox" 
                  :checked="isSessionSelected(sess.id)"
                  @change="toggleSessionSelection(sess.id)"
                  class="w-3.5 h-3.5 rounded bg-[#12141a] border-[#3b4252] text-blue-500 focus:ring-0 focus:ring-offset-0 cursor-pointer"
                />
              </div>

              <!-- Drag Handle Icon (when NOT in select mode) -->
              <span v-else class="opacity-0 group-hover:opacity-60 cursor-grab text-gray-500 hover:text-gray-300 shrink-0" title="Drag to re-order session">
                <svg class="w-2.5 h-2.5" fill="currentColor" viewBox="0 0 20 20">
                  <path d="M7 2a2 2 0 10.001 4.001A2 2 0 007 2zm0 6a2 2 0 10.001 4.001A2 2 0 007 8zm0 6a2 2 0 10.001 4.001A2 2 0 007 14zm6-12a2 2 0 10.001 4.001A2 2 0 0013 2zm0 6a2 2 0 10.001 4.001A2 2 0 0013 8zm0 6a2 2 0 10.001 4.001A2 2 0 0013 14z"/>
                </svg>
              </span>

              <!-- Active Status Indicator Dot -->
              <span 
                v-if="isActiveSession(sess.id)" 
                class="w-2 h-2 rounded-full bg-emerald-400 shadow-sm shadow-emerald-400/80 animate-pulse shrink-0" 
                title="Active session open in connected tab"
              ></span>

              <!-- Protocol Badge -->
              <span 
                v-if="sess.protocol === 'rdp'" 
                class="px-1 py-0.2 text-[9px] font-bold rounded bg-purple-900/40 text-purple-400 border border-purple-700/50 shrink-0"
              >
                RDP
              </span>
              <span 
                v-else 
                class="px-1 py-0.2 text-[9px] font-bold rounded bg-blue-900/40 text-blue-400 border border-blue-700/50 shrink-0"
              >
                SSH
              </span>

              <!-- Session Name & Host details -->
              <div class="truncate flex-1 min-w-0">
                <div class="truncate font-medium text-gray-200 group-hover:text-white" :title="sess.name">{{ sess.name }}</div>
                <div class="text-[10px] text-gray-400 group-hover:text-gray-300 truncate font-mono" :title="(sess.username ? sess.username + '@' : '') + sess.host + ':' + sess.port">
                  {{ sess.username ? sess.username + '@' : '' }}{{ sess.host }}:{{ sess.port }}
                </div>
              </div>
            </div>

            <!-- Action Menu: Underneath on a new row (hidden during Select Mode) -->
            <div v-if="!selectMode" class="hidden group-hover:flex items-center justify-end gap-1 mt-1 pt-1 border-t border-[#3b4252]/40 text-gray-400">
              <!-- Connect -->
              <button 
                @click.stop="$emit('connect-session', sess)" 
                class="flex items-center px-1 py-0.5 text-green-400 hover:text-green-300 hover:bg-green-950/40 rounded transition" 
                title="Connect"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M14.752 11.168l-3.197-2.132A1 1 0 0010 9.87v4.263a1 1 0 001.555.832l3.197-2.132a1 1 0 000-1.664z"/>
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M21 12a9 9 0 11-18 0 9 9 0 0118 0z"/>
                </svg>
              </button>

              <!-- Duplicate / Clone -->
              <button 
                @click.stop="$emit('duplicate-session', sess)" 
                class="flex items-center gap-1 px-1 py-0.5 text-[10px] text-gray-300 hover:text-cyan-400 hover:bg-[#1a1d24] rounded transition" 
                title="Duplicate / Clone Session"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 7v8a2 2 0 002 2h6M8 7V5a2 2 0 012-2h4.586a1 1 0 01.707.293l4.414 4.414a1 1 0 01.293.707V15a2 2 0 01-2 2h-2M8 7H6a2 2 0 00-2 2v10a2 2 0 002 2h8a2 2 0 002-2v-2"/>
                </svg>
                <span>Clone</span>
              </button>

              <!-- Edit -->
              <button 
                @click.stop="$emit('edit-session', sess)" 
                class="flex items-center gap-1 px-1 py-0.5 text-[10px] text-gray-300 hover:text-blue-400 hover:bg-[#1a1d24] rounded transition" 
                title="Edit Session"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M11 5H6a2 2 0 00-2 2v11a2 2 0 002 2h11a2 2 0 002-2v-5m-1.414-9.414a2 2 0 112.828 2.828L11.828 15H9v-2.828l8.586-8.586z"/>
                </svg>
                <span>Edit</span>
              </button>

              <!-- Copy Connection Command -->
              <button 
                @click.stop="copySessionConnection(sess)" 
                class="flex items-center gap-1 px-1 py-0.5 text-[10px] text-gray-400 hover:text-yellow-400 hover:bg-[#1a1d24] rounded transition" 
                :title="copiedSessionId === sess.id ? 'Copied to clipboard!' : 'Copy Connection Command'"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 16H6a2 2 0 01-2-2V6a2 2 0 012-2h8a2 2 0 012 2v2m-6 12h8a2 2 0 002-2v-8a2 2 0 00-2-2h-8a2 2 0 00-2 2v8a2 2 0 002 2z"/>
                </svg>
                <span>{{ copiedSessionId === sess.id ? 'Copied!' : 'Copy' }}</span>
              </button>

              <!-- Delete -->
              <button 
                @click.stop="requestDeleteSession(sess)" 
                class="p-0.5 text-gray-400 hover:text-red-400 hover:bg-[#1a1d24] rounded transition" 
                title="Delete Session"
              >
                <svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
                </svg>
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Sidebar Footer (Normal Mode) -->
    <div v-if="!selectMode" class="p-2.5 border-t border-[#2e3440] bg-[#161920] flex items-center justify-between text-[11px] text-gray-500">
      <span>{{ sessions.length }} Saved Sessions</span>
      <span class="flex items-center gap-1 text-emerald-400">
        <span class="w-1.5 h-1.5 rounded-full bg-emerald-500 animate-pulse"></span>
        Ready
      </span>
    </div>

    <!-- Bulk Action Footer (Select Mode) -->
    <div v-else class="p-2.5 border-t border-blue-600/40 bg-[#161c28] flex flex-col gap-2 text-xs shadow-xl animate-in slide-in-from-bottom-2 duration-150">
      <div class="flex items-center justify-between">
        <span class="font-semibold text-blue-300 text-xs flex items-center gap-1.5">
          <span class="w-2 h-2 rounded-full bg-blue-500"></span>
          {{ selectedSessionIds.length }} Selected
        </span>
        <button 
          v-if="selectedSessionIds.length > 0"
          @click="clearSelection" 
          class="text-[11px] text-gray-400 hover:text-white hover:underline"
        >
          Deselect All
        </button>
        <span v-else class="text-[11px] text-gray-500">Click sessions to select</span>
      </div>

      <!-- Action Buttons Row -->
      <div class="flex items-center gap-2">
        <!-- Move To... Button -->
        <button 
          :disabled="selectedSessionIds.length === 0"
          @click="showBulkMoveModal = true"
          class="flex-1 flex items-center justify-center gap-1.5 px-2.5 py-1.5 rounded font-semibold text-xs transition shadow-sm"
          :class="selectedSessionIds.length > 0 
            ? 'bg-blue-600 hover:bg-blue-500 text-white cursor-pointer' 
            : 'bg-gray-800 text-gray-500 cursor-not-allowed'"
          title="Move selected sessions to a category"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 7v10a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-6l-2-2H5a2 2 0 00-2 2z"/>
          </svg>
          <span>Move To...</span>
        </button>

        <!-- Batch Delete Button -->
        <button 
          :disabled="selectedSessionIds.length === 0"
          @click="requestBatchDeleteSelected" 
          class="p-1.5 rounded transition"
          :class="selectedSessionIds.length > 0 
            ? 'bg-red-950/60 hover:bg-red-900 border border-red-700/60 text-red-300 cursor-pointer' 
            : 'bg-gray-800 text-gray-600 border border-transparent cursor-not-allowed'"
          title="Delete selected sessions"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
          </svg>
        </button>

        <!-- Exit Select Mode Button -->
        <button 
          @click="toggleSelectMode" 
          class="px-2 py-1.5 rounded text-[11px] text-gray-400 hover:text-white hover:bg-[#282d37] border border-[#3b4252] transition"
          title="Done selecting"
        >
          Done
        </button>
      </div>
    </div>

    <!-- Custom Context Menu Floating Overlay -->
    <div 
      v-if="contextMenu.show" 
      :style="{ top: `${contextMenu.y}px`, left: `${contextMenu.x}px` }"
      class="fixed z-50 w-52 bg-[#1e222b] border border-[#3b4252] rounded-lg shadow-2xl py-1 text-xs text-gray-200 select-none backdrop-blur-md animate-in fade-in zoom-in-95 duration-100"
      @click.stop
    >
      <!-- Session Context Menu Items -->
      <template v-if="contextMenu.type === 'session'">
        <div class="px-2.5 py-1 text-[10px] font-semibold text-gray-400 border-b border-[#2d3340] truncate">
          {{ contextMenu.target?.name }}
        </div>
        
        <button 
          @click="triggerContextAction('connect')"
          class="w-full flex items-center gap-2 px-3 py-1.5 hover:bg-blue-600/30 hover:text-blue-300 text-left transition"
        >
          <svg class="w-3.5 h-3.5 text-green-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M14.752 11.168l-3.197-2.132A1 1 0 0010 9.87v4.263a1 1 0 001.555.832l3.197-2.132a1 1 0 000-1.664z"/>
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M21 12a9 9 0 11-18 0 9 9 0 0118 0z"/>
          </svg>
          <span>Connect</span>
        </button>

        <button 
          @click="triggerContextAction('duplicate')"
          class="w-full flex items-center gap-2 px-3 py-1.5 hover:bg-blue-600/30 hover:text-blue-300 text-left transition"
        >
          <svg class="w-3.5 h-3.5 text-cyan-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 7v8a2 2 0 002 2h6M8 7V5a2 2 0 012-2h4.586a1 1 0 01.707.293l4.414 4.414a1 1 0 01.293.707V15a2 2 0 01-2 2h-2M8 7H6a2 2 0 00-2 2v10a2 2 0 002 2h8a2 2 0 002-2v-2"/>
          </svg>
          <span>Duplicate / Clone</span>
        </button>

        <button 
          @click="triggerContextAction('edit')"
          class="w-full flex items-center gap-2 px-3 py-1.5 hover:bg-blue-600/30 hover:text-blue-300 text-left transition"
        >
          <svg class="w-3.5 h-3.5 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M11 5H6a2 2 0 00-2 2v11a2 2 0 002 2h11a2 2 0 002-2v-5m-1.414-9.414a2 2 0 112.828 2.828L11.828 15H9v-2.828l8.586-8.586z"/>
          </svg>
          <span>Edit Session</span>
        </button>

        <button 
          @click="triggerContextAction('copy-connection')"
          class="w-full flex items-center gap-2 px-3 py-1.5 hover:bg-blue-600/30 hover:text-blue-300 text-left transition"
        >
          <svg class="w-3.5 h-3.5 text-yellow-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 16H6a2 2 0 01-2-2V6a2 2 0 012-2h8a2 2 0 012 2v2m-6 12h8a2 2 0 002-2v-8a2 2 0 00-2-2h-8a2 2 0 00-2 2v8a2 2 0 002 2z"/>
          </svg>
          <span>{{ contextMenuCopyFeedback || 'Copy Connection String' }}</span>
        </button>

        <div class="h-[1px] bg-[#2d3340] my-1"></div>

        <button 
          @click="triggerContextAction('delete')"
          class="w-full flex items-center gap-2 px-3 py-1.5 hover:bg-red-600/30 text-red-400 hover:text-red-300 text-left transition"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
          </svg>
          <span>Delete Session</span>
        </button>
      </template>

      <!-- Folder Context Menu Items -->
      <template v-else-if="contextMenu.type === 'folder'">
        <div class="px-2.5 py-1 text-[10px] font-semibold text-gray-400 border-b border-[#2d3340] truncate">
          Folder: {{ contextMenu.target?.name }}
        </div>

        <button 
          @click="triggerContextAction('new-session-in-folder')"
          class="w-full flex items-center gap-2 px-3 py-1.5 hover:bg-blue-600/30 hover:text-blue-300 text-left transition"
        >
          <svg class="w-3.5 h-3.5 text-green-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/>
          </svg>
          <span>New Session Here</span>
        </button>

        <button 
          @click="triggerContextAction('rename-folder')"
          class="w-full flex items-center gap-2 px-3 py-1.5 hover:bg-blue-600/30 hover:text-blue-300 text-left transition"
        >
          <svg class="w-3.5 h-3.5 text-blue-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15.232 5.232l3.536 3.536m-2.036-5.036a2.5 2.5 0 113.536 3.536L6.5 21.036H3v-3.572L16.732 3.732z"/>
          </svg>
          <span>Rename Folder</span>
        </button>

        <div class="h-[1px] bg-[#2d3340] my-1"></div>

        <button 
          @click="triggerContextAction('delete-folder')"
          class="w-full flex items-center gap-2 px-3 py-1.5 hover:bg-red-600/30 text-red-400 hover:text-red-300 text-left transition"
        >
          <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/>
          </svg>
          <span>Delete Folder</span>
        </button>
      </template>
    </div>

    <!-- Bulk Move Category Modal -->
    <BulkMoveModal
      :show="showBulkMoveModal"
      :count="selectedSessionIds.length"
      :folders="availableCategoryNames"
      @close="showBulkMoveModal = false"
      @confirm="handleBulkMove"
    />
  </aside>
</template>

<script setup>
import { ref, computed, onMounted, onBeforeUnmount, nextTick } from 'vue'
import BulkMoveModal from './BulkMoveModal.vue'

const props = defineProps({
  sessions: {
    type: Array,
    default: () => []
  },
  activeSessionIds: {
    type: Array,
    default: () => []
  }
})

const emit = defineEmits([
  'connect-session',
  'edit-session',
  'duplicate-session',
  'refresh-sessions',
  'delete-session',
  'delete-batch',
  'delete-folder',
  'open-session-modal',
  'open-import-modal',
  'collapse'
])

const searchQuery = ref('')
const collapsedFolders = ref({})

// Bulk Selection State
const selectMode = ref(false)
const selectedSessionIds = ref([])
const showBulkMoveModal = ref(false)

const availableCategoryNames = computed(() => {
  const set = new Set()
  for (const s of props.sessions) {
    if (s.folder && s.folder.trim()) {
      set.add(s.folder.trim())
    }
  }
  return Array.from(set).sort()
})

const totalFilteredSessionsCount = computed(() => {
  return filteredFolders.value.reduce((acc, f) => acc + f.sessions.length, 0)
})

function toggleSelectMode() {
  selectMode.value = !selectMode.value
  if (!selectMode.value) {
    selectedSessionIds.value = []
  }
}

function isSessionSelected(id) {
  return selectedSessionIds.value.includes(id)
}

function toggleSessionSelection(id) {
  const idx = selectedSessionIds.value.indexOf(id)
  if (idx !== -1) {
    selectedSessionIds.value.splice(idx, 1)
  } else {
    selectedSessionIds.value.push(id)
  }
}

function isFolderFullySelected(folder) {
  if (!folder.sessions || folder.sessions.length === 0) return false
  return folder.sessions.every(s => selectedSessionIds.value.includes(s.id))
}

function isFolderPartiallySelected(folder) {
  if (!folder.sessions || folder.sessions.length === 0) return false
  const hasSome = folder.sessions.some(s => selectedSessionIds.value.includes(s.id))
  return hasSome && !isFolderFullySelected(folder)
}

function toggleFolderSelection(folder) {
  if (isFolderFullySelected(folder)) {
    const idsToRemove = new Set(folder.sessions.map(s => s.id))
    selectedSessionIds.value = selectedSessionIds.value.filter(id => !idsToRemove.has(id))
  } else {
    const current = new Set(selectedSessionIds.value)
    for (const s of folder.sessions) {
      current.add(s.id)
    }
    selectedSessionIds.value = Array.from(current)
  }
}

function selectAllFilteredSessions() {
  const current = new Set(selectedSessionIds.value)
  for (const f of filteredFolders.value) {
    for (const s of f.sessions) {
      current.add(s.id)
    }
  }
  selectedSessionIds.value = Array.from(current)
}

function clearSelection() {
  selectedSessionIds.value = []
}

function requestBatchDeleteSelected() {
  if (selectedSessionIds.value.length === 0) return
  emit('delete-batch', [...selectedSessionIds.value])
}

async function handleBulkMove(targetFolder) {
  if (selectedSessionIds.value.length === 0) return
  try {
    const res = await fetch('/api/sessions/batch-folder', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ids: selectedSessionIds.value,
        folder: targetFolder
      })
    })
    if (res.ok) {
      selectedSessionIds.value = []
      selectMode.value = false
      emit('refresh-sessions')
    }
  } catch (err) {
    console.error('Failed to batch move sessions:', err)
  }
}

// Folder Renaming State
const editingFolderName = ref('')
const editingFolderNewName = ref('')
const folderInputRef = ref(null)

// Custom Ordering State
const folderOrder = ref([])
const sessionOrder = ref([])

// Drag & Drop State
const draggedType = ref('') // 'folder' | 'session' | ''
const draggedFolder = ref('')
const draggedSession = ref(null)
const draggedSessionFolder = ref('')
const dropTargetFolder = ref('')
const dropTargetFolderPosition = ref('after') // 'before' | 'after'
const dropTargetSessionId = ref('')
const dropTargetSessionPosition = ref('after') // 'before' | 'after'

onMounted(() => {
  loadOrders()
})

async function loadOrders() {
  try {
    const [fRes, sRes] = await Promise.all([
      fetch('/api/settings/folder_order'),
      fetch('/api/settings/session_order')
    ])
    if (fRes.ok) {
      const data = await fRes.json()
      if (data.value) {
        try { folderOrder.value = JSON.parse(data.value) } catch (_) {}
      }
    }
    if (sRes.ok) {
      const data = await sRes.json()
      if (data.value) {
        try { sessionOrder.value = JSON.parse(data.value) } catch (_) {}
      }
    }
  } catch (err) {
    console.error('Error loading order settings:', err)
  }
}

async function saveFolderOrder() {
  try {
    await fetch('/api/settings/folder_order', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ value: JSON.stringify(folderOrder.value) })
    })
  } catch (err) {
    console.error('Failed to save folder order:', err)
  }
}

async function saveSessionOrder() {
  try {
    await fetch('/api/settings/session_order', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ value: JSON.stringify(sessionOrder.value) })
    })
  } catch (err) {
    console.error('Failed to save session order:', err)
  }
}

function toggleFolder(folder) {
  if (editingFolderName.value === folder) return
  collapsedFolders.value[folder] = !collapsedFolders.value[folder]
}

function refreshSessions() {
  emit('refresh-sessions')
}

// Active Session Check
function isActiveSession(id) {
  if (!id || !props.activeSessionIds) return false
  return props.activeSessionIds.includes(id)
}

// Copy Connection Command String
const copiedSessionId = ref('')
const contextMenuCopyFeedback = ref('')
let copyTimeout = null

async function copySessionConnection(sess) {
  let cmd = ''
  if (sess.protocol === 'rdp') {
    cmd = `${sess.host}:${sess.port || 3389}`
  } else {
    const user = sess.username ? `${sess.username}@` : ''
    const port = sess.port && sess.port !== 22 ? ` -p ${sess.port}` : ''
    cmd = `ssh ${user}${sess.host}${port}`
  }
  try {
    await navigator.clipboard.writeText(cmd)
    copiedSessionId.value = sess.id
    contextMenuCopyFeedback.value = 'Copied to clipboard!'
    clearTimeout(copyTimeout)
    copyTimeout = setTimeout(() => {
      copiedSessionId.value = ''
      contextMenuCopyFeedback.value = ''
      closeContextMenu()
    }, 1200)
  } catch (err) {
    console.error('Clipboard copy failed:', err)
  }
}

// Context Menu State & Actions
const contextMenu = ref({
  show: false,
  x: 0,
  y: 0,
  type: '', // 'session' | 'folder'
  target: null
})

function openSessionContextMenu(e, sess) {
  const menuWidth = 210
  const menuHeight = 220
  const x = Math.min(e.clientX, window.innerWidth - menuWidth - 10)
  const y = Math.min(e.clientY, window.innerHeight - menuHeight - 10)
  contextMenu.value = {
    show: true,
    x: Math.max(10, x),
    y: Math.max(10, y),
    type: 'session',
    target: sess
  }
}

function openFolderContextMenu(e, folder) {
  const menuWidth = 210
  const menuHeight = 160
  const x = Math.min(e.clientX, window.innerWidth - menuWidth - 10)
  const y = Math.min(e.clientY, window.innerHeight - menuHeight - 10)
  contextMenu.value = {
    show: true,
    x: Math.max(10, x),
    y: Math.max(10, y),
    type: 'folder',
    target: folder
  }
}

function closeContextMenu() {
  contextMenu.value.show = false
  contextMenuCopyFeedback.value = ''
}

function triggerContextAction(action) {
  const target = contextMenu.value.target
  if (!target) return

  switch (action) {
    case 'connect':
      emit('connect-session', target)
      closeContextMenu()
      break
    case 'duplicate':
      emit('duplicate-session', target)
      closeContextMenu()
      break
    case 'edit':
      emit('edit-session', target)
      closeContextMenu()
      break
    case 'copy-connection':
      copySessionConnection(target)
      break
    case 'delete':
      requestDeleteSession(target)
      closeContextMenu()
      break
    case 'new-session-in-folder':
      newSessionInFolder(target.name)
      closeContextMenu()
      break
    case 'rename-folder':
      closeContextMenu()
      startFolderRename(target.name)
      break
    case 'delete-folder':
      requestDeleteFolder(target.name, target.sessions.length)
      closeContextMenu()
      break
  }
}

// Window Listeners for Click-Away and Escape
function onWindowClick() {
  closeContextMenu()
}

function onWindowKeydown(e) {
  if (e.key === 'Escape') {
    closeContextMenu()
  }
}

onMounted(() => {
  window.addEventListener('click', onWindowClick)
  window.addEventListener('keydown', onWindowKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('click', onWindowClick)
  window.removeEventListener('keydown', onWindowKeydown)
})

// Deletion & Creation Triggers
function requestDeleteSession(sess) {
  closeContextMenu()
  emit('delete-session', sess)
}

function requestDeleteFolder(folderName, sessionCount) {
  closeContextMenu()
  emit('delete-folder', { name: folderName, count: sessionCount })
}

function newSessionInFolder(folderName) {
  closeContextMenu()
  emit('open-session-modal', { defaultFolder: folderName })
}

// Folder Inline Renaming
function startFolderRename(name) {
  editingFolderName.value = name
  editingFolderNewName.value = name
  nextTick(() => {
    if (folderInputRef.value && folderInputRef.value[0]) {
      folderInputRef.value[0].focus()
      folderInputRef.value[0].select()
    }
  })
}

function cancelFolderRename() {
  editingFolderName.value = ''
  editingFolderNewName.value = ''
}

async function saveFolderRename(oldName) {
  const newName = editingFolderNewName.value.trim()
  if (!newName || newName === oldName) {
    cancelFolderRename()
    return
  }

  try {
    const res = await fetch('/api/folders/rename', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ old_name: oldName, new_name: newName })
    })
    if (res.ok) {
      // Update local folderOrder array if present
      const idx = folderOrder.value.indexOf(oldName)
      if (idx !== -1) {
        folderOrder.value[idx] = newName
        await saveFolderOrder()
      }
      cancelFolderRename()
      emit('refresh-sessions')
    }
  } catch (err) {
    console.error('Failed to rename folder:', err)
  }
}

// Move Session to Folder
async function moveSessionToFolder(sessionId, targetFolder) {
  try {
    const res = await fetch(`/api/sessions/${sessionId}/folder`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ folder: targetFolder })
    })
    if (res.ok) {
      emit('refresh-sessions')
    }
  } catch (err) {
    console.error('Failed to move session folder:', err)
  }
}

// Folder Drag & Drop Handlers
function onFolderDragStart(e, folderName) {
  draggedType.value = 'folder'
  draggedFolder.value = folderName
  e.dataTransfer.effectAllowed = 'move'
  e.dataTransfer.setData('text/plain', folderName)
}

function onFolderDragOver(e, targetFolderName) {
  if (draggedType.value === 'folder') {
    if (draggedFolder.value !== targetFolderName) {
      dropTargetFolder.value = targetFolderName
      const rect = e.currentTarget.getBoundingClientRect()
      dropTargetFolderPosition.value = (e.clientY - rect.top) < (rect.height / 2) ? 'before' : 'after'
    }
  } else if (draggedType.value === 'session') {
    dropTargetFolder.value = targetFolderName
    dropTargetFolderPosition.value = 'after'
  }
}

function onFolderDragLeave(e, targetFolderName) {
  if (dropTargetFolder.value === targetFolderName) {
    dropTargetFolder.value = ''
  }
}

async function onFolderDrop(e, targetFolderName) {
  const target = dropTargetFolder.value || targetFolderName
  dropTargetFolder.value = ''

  if (draggedType.value === 'folder' && draggedFolder.value) {
    if (draggedFolder.value === target) return
    const currentList = filteredFolders.value.map(f => f.name)
    const fromIdx = currentList.indexOf(draggedFolder.value)
    let toIdx = currentList.indexOf(target)
    if (fromIdx !== -1 && toIdx !== -1) {
      currentList.splice(fromIdx, 1)
      if (dropTargetFolderPosition.value === 'after') {
        toIdx = currentList.indexOf(target) + 1
      } else {
        toIdx = currentList.indexOf(target)
      }
      currentList.splice(toIdx, 0, draggedFolder.value)
      folderOrder.value = currentList
      await saveFolderOrder()
    }
  } else if (draggedType.value === 'session' && draggedSession.value) {
    // Dropping a session onto a folder header moves it into that folder
    if (draggedSession.value.folder !== target) {
      await moveSessionToFolder(draggedSession.value.id, target)
    }
  }

  draggedType.value = ''
  draggedFolder.value = ''
  draggedSession.value = null
}

// Session Drag & Drop Handlers
function onSessionDragStart(e, sess, folderName) {
  draggedType.value = 'session'
  draggedSession.value = sess
  draggedSessionFolder.value = folderName
  e.dataTransfer.effectAllowed = 'move'
  e.dataTransfer.setData('text/plain', sess.id)
}

function onSessionDragOver(e, targetSess, targetFolderName) {
  if (draggedType.value === 'session' && draggedSession.value?.id !== targetSess.id) {
    dropTargetSessionId.value = targetSess.id
    const rect = e.currentTarget.getBoundingClientRect()
    dropTargetSessionPosition.value = (e.clientY - rect.top) < (rect.height / 2) ? 'before' : 'after'
  }
}

function onSessionDragLeave(e, targetSess) {
  if (dropTargetSessionId.value === targetSess.id) {
    dropTargetSessionId.value = ''
  }
}

async function onSessionDrop(e, targetSess, targetFolderName) {
  const targetId = targetSess.id
  dropTargetSessionId.value = ''

  if (draggedType.value !== 'session' || !draggedSession.value) return
  const srcSess = draggedSession.value
  if (srcSess.id === targetId) return

  // Move across folders if target is in a different folder
  if (srcSess.folder !== targetFolderName) {
    await moveSessionToFolder(srcSess.id, targetFolderName)
  }

  // Update session order
  const allIds = props.sessions.map(s => s.id)
  const currentOrder = sessionOrder.value.length > 0 ? [...sessionOrder.value] : [...allIds]
  for (const id of allIds) {
    if (!currentOrder.includes(id)) currentOrder.push(id)
  }

  const fromIdx = currentOrder.indexOf(srcSess.id)
  let toIdx = currentOrder.indexOf(targetId)
  if (fromIdx !== -1 && toIdx !== -1) {
    currentOrder.splice(fromIdx, 1)
    if (dropTargetSessionPosition.value === 'after') {
      toIdx = currentOrder.indexOf(targetId) + 1
    } else {
      toIdx = currentOrder.indexOf(targetId)
    }
    currentOrder.splice(toIdx, 0, srcSess.id)
    sessionOrder.value = currentOrder
    await saveSessionOrder()
  }

  draggedType.value = ''
  draggedSession.value = null
}

// Group sessions by folder, apply search query, and respect custom ordering
const filteredFolders = computed(() => {
  const query = searchQuery.value.toLowerCase().trim()
  const groups = {}

  for (const s of props.sessions) {
    if (query) {
      const matchName = s.name.toLowerCase().includes(query)
      const matchHost = s.host.toLowerCase().includes(query)
      const matchUser = (s.username || '').toLowerCase().includes(query)
      const matchFolder = (s.folder || '').toLowerCase().includes(query)
      if (!matchName && !matchHost && !matchUser && !matchFolder) {
        continue
      }
    }

    const folderName = s.folder || 'Default'
    if (!groups[folderName]) {
      groups[folderName] = []
    }
    groups[folderName].push(s)
  }

  // Sort sessions within each folder by sessionOrder
  for (const fName in groups) {
    groups[fName].sort((a, b) => {
      const idxA = sessionOrder.value.indexOf(a.id)
      const idxB = sessionOrder.value.indexOf(b.id)
      if (idxA !== -1 && idxB !== -1) return idxA - idxB
      if (idxA !== -1) return -1
      if (idxB !== -1) return 1
      return a.name.localeCompare(b.name)
    })
  }

  // Sort folders by folderOrder
  const allFolderNames = Object.keys(groups)
  allFolderNames.sort((a, b) => {
    const idxA = folderOrder.value.indexOf(a)
    const idxB = folderOrder.value.indexOf(b)
    if (idxA !== -1 && idxB !== -1) return idxA - idxB
    if (idxA !== -1) return -1
    if (idxB !== -1) return 1
    return a.localeCompare(b)
  })

  return allFolderNames.map(name => ({
    name,
    sessions: groups[name]
  }))
})
</script>
