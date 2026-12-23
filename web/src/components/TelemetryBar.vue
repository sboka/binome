<template>
  <div class="h-7 bg-[#161920] border-t border-[#2e3440] px-3 flex items-center justify-between text-[11px] font-mono text-gray-400 select-none shrink-0 overflow-x-auto">
    <!-- Left: Telemetry Meters -->
    <div class="flex items-center gap-4 shrink-0">
      <!-- CPU Metric -->
      <div class="flex items-center gap-1.5" title="CPU Usage">
        <span class="text-gray-500 font-semibold">CPU:</span>
        <div class="w-16 h-2 bg-[#282d37] rounded overflow-hidden">
          <div 
            class="h-full transition-all duration-500 rounded"
            :class="cpuColor"
            :style="{ width: `${Math.min(100, Math.max(0, metrics.cpu_percent || 0))}%` }"
          ></div>
        </div>
        <span class="w-10 text-right">{{ (metrics.cpu_percent || 0).toFixed(1) }}%</span>
      </div>

      <!-- RAM Metric -->
      <div class="flex items-center gap-1.5" title="RAM Usage">
        <span class="text-gray-500 font-semibold">RAM:</span>
        <div class="w-16 h-2 bg-[#282d37] rounded overflow-hidden">
          <div 
            class="h-full transition-all duration-500 rounded"
            :class="ramColor"
            :style="{ width: `${Math.min(100, Math.max(0, metrics.ram_percent || 0))}%` }"
          ></div>
        </div>
        <span class="w-10 text-right">{{ (metrics.ram_percent || 0).toFixed(1) }}%</span>
        <span class="text-[10px] text-gray-500 hidden sm:inline">
          ({{ formatBytes(metrics.ram_used_bytes) }}/{{ formatBytes(metrics.ram_total_bytes) }})
        </span>
      </div>

      <!-- Disk Metric -->
      <div class="flex items-center gap-1.5" title="Root Disk Usage">
        <span class="text-gray-500 font-semibold">DISK:</span>
        <div class="w-16 h-2 bg-[#282d37] rounded overflow-hidden">
          <div 
            class="h-full bg-cyan-500 transition-all duration-500 rounded"
            :style="{ width: `${Math.min(100, Math.max(0, metrics.disk_percent || 0))}%` }"
          ></div>
        </div>
        <span class="w-10 text-right">{{ (metrics.disk_percent || 0).toFixed(1) }}%</span>
      </div>

      <!-- Network I/O -->
      <div class="flex items-center gap-2 text-[10px]" title="Network RX / TX Rates">
        <div class="flex items-center gap-1 text-emerald-400">
          <span>↓</span>
          <span>{{ formatSpeed(metrics.net_rx_bytes_sec) }}</span>
        </div>
        <div class="flex items-center gap-1 text-sky-400">
          <span>↑</span>
          <span>{{ formatSpeed(metrics.net_tx_bytes_sec) }}</span>
        </div>
      </div>
    </div>

    <!-- Right: Load Avg, Uptime & Host Status -->
    <div class="flex items-center gap-3 shrink-0 text-[10px] text-gray-400">
      <div v-if="metrics.load_avg_1" class="hidden md:flex items-center gap-1">
        <span class="text-gray-500 font-semibold">LOAD:</span>
        <span class="text-gray-300">{{ metrics.load_avg_1.toFixed(2) }}, {{ metrics.load_avg_5.toFixed(2) }}, {{ metrics.load_avg_15.toFixed(2) }}</span>
      </div>

      <div v-if="metrics.uptime_seconds" class="hidden lg:flex items-center gap-1">
        <span class="text-gray-500 font-semibold">UPTIME:</span>
        <span class="text-gray-300">{{ formatUptime(metrics.uptime_seconds) }}</span>
      </div>

      <div class="flex items-center gap-1 text-emerald-400">
        <span class="w-1.5 h-1.5 rounded-full bg-emerald-500 animate-pulse"></span>
        <span class="font-sans text-[10px]">LIVE</span>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  metrics: {
    type: Object,
    default: () => ({})
  }
})

const cpuColor = computed(() => {
  const p = props.metrics.cpu_percent || 0
  if (p > 85) return 'bg-red-500'
  if (p > 60) return 'bg-amber-500'
  return 'bg-blue-500'
})

const ramColor = computed(() => {
  const p = props.metrics.ram_percent || 0
  if (p > 85) return 'bg-red-500'
  if (p > 60) return 'bg-amber-500'
  return 'bg-emerald-500'
})

function formatBytes(bytes) {
  if (!bytes) return '0 MB'
  const gb = bytes / (1024 * 1024 * 1024)
  if (gb >= 1) return `${gb.toFixed(1)} GB`
  const mb = bytes / (1024 * 1024)
  return `${mb.toFixed(0)} MB`
}

function formatSpeed(bytesPerSec) {
  if (!bytesPerSec || bytesPerSec <= 0) return '0 B/s'
  if (bytesPerSec > 1024 * 1024) {
    return `${(bytesPerSec / (1024 * 1024)).toFixed(1)} MB/s`
  }
  if (bytesPerSec > 1024) {
    return `${(bytesPerSec / 1024).toFixed(1)} KB/s`
  }
  return `${Math.round(bytesPerSec)} B/s`
}

function formatUptime(seconds) {
  if (!seconds) return '0m'
  const d = Math.floor(seconds / 86400)
  const h = Math.floor((seconds % 86400) / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  if (d > 0) return `${d}d ${h}h`
  if (h > 0) return `${h}h ${m}m`
  return `${m}m`
}
</script>
