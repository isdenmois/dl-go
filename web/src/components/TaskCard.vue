<script setup lang="ts">
import { computed } from 'vue'
import { fmtBytes, fmtDuration } from '../lib/format'
import { useDownloadsStore } from '../stores/downloads'
import type { DownloadTask } from '../types'

const props = defineProps<{ task: DownloadTask }>()
const store = useDownloadsStore()

const title = computed(() =>
  props.task.filename && props.task.filename !== '' ? props.task.filename : props.task.url,
)

const pct = computed(() =>
  props.task.total_size > 0
    ? Math.min(100, Math.round((props.task.size / props.task.total_size) * 100))
    : 0,
)

const terminal = computed(() => props.task.status === 'completed' || props.task.status === 'failed')

const eta = computed(() => {
  if (
    props.task.status !== 'downloading' ||
    props.task.speed_mbps <= 0 ||
    props.task.total_size <= 0
  )
    return ''
  const remaining = props.task.total_size - props.task.size
  if (remaining <= 0) return ''
  return fmtDuration(remaining / (props.task.speed_mbps * 1024 * 1024))
})

const badgeClass = computed(() => {
  switch (props.task.status) {
    case 'downloading':
      return 'border-accent text-accent'
    case 'completed':
      return 'border-ok text-ok'
    case 'failed':
      return 'border-err text-err'
    case 'paused':
      return 'border-warn text-warn'
    default:
      return 'border-border text-muted'
  }
})
</script>

<template>
  <div class="mb-2.5 rounded-[10px] border border-border bg-panel px-4 py-3.5">
    <div class="mb-2.5 flex items-center gap-2.5">
      <div class="flex-1 break-all font-medium">
        <a :href="task.url" target="_blank" rel="noreferrer" class="text-text hover:text-accent">{{
          title
        }}</a>
      </div>
      <span
        :class="`${badgeClass} rounded-full border px-2 py-0.5 text-[11px] font-semibold uppercase tracking-wide`"
      >
        {{ task.status }}
      </span>
    </div>

    <div
      v-if="task.total_size > 0"
      data-testid="progress"
      :class="task.status === 'completed' ? 'mt-2 mb-2 h-2 overflow-hidden rounded-full bg-ok' : 'mt-2 mb-2 h-2 overflow-hidden rounded-full bg-border'"
    >
      <div
        :style="{ width: `${pct}%` }"
        :class="task.status === 'completed' ? 'h-full bg-ok' : 'h-full bg-accent'"
      />
    </div>

    <div class="flex flex-wrap gap-4 text-xs text-muted">
      <span>{{ fmtBytes(task.size) }} / {{ fmtBytes(task.total_size) }} ({{ pct }}%)</span>
      <span v-if="task.speed_mbps > 0">{{ task.speed_mbps.toFixed(1) }} MB/s</span>
      <span v-if="eta" data-testid="eta">{{ eta }}</span>
      <span v-if="task.retries > 0">retry {{ task.retries }}</span>
      <span v-if="task.error" class="text-err">{{ task.error }}</span>
      <span v-if="!terminal && task.status !== 'downloading'">queued</span>
    </div>

    <div class="mt-3 flex gap-2">
      <template v-if="task.status === 'downloading'">
        <button
          type="button"
          class="rounded-lg border border-border bg-transparent px-3 py-1.5 text-text hover:border-accent"
          @click="store.pause(task.id)"
        >
          Pause
        </button>
        <button
          type="button"
          class="rounded-lg border border-border bg-transparent px-3 py-1.5 text-text hover:border-err hover:text-err"
          @click="store.cancel(task.id)"
        >
          Cancel
        </button>
      </template>
      <template v-else-if="task.status === 'paused' || task.status === 'failed'">
        <button
          type="button"
          class="rounded-lg border border-accent2 bg-accent2 px-3 py-1.5 text-white hover:bg-accent"
          @click="store.resume(task.id)"
        >
          Resume
        </button>
        <button
          type="button"
          class="rounded-lg border border-border bg-transparent px-3 py-1.5 text-text hover:border-err hover:text-err"
          @click="store.cancel(task.id)"
        >
          Cancel
        </button>
      </template>
      <template v-else-if="task.status === 'pending'">
        <button
          type="button"
          class="rounded-lg border border-border bg-transparent px-3 py-1.5 text-text hover:border-err hover:text-err"
          @click="store.cancel(task.id)"
        >
          Cancel
        </button>
      </template>
      <template v-else>
        <button
          type="button"
          class="rounded-lg border border-border bg-transparent px-3 py-1.5 text-text hover:border-err hover:text-err"
          @click="store.cancel(task.id)"
        >
          Remove
        </button>
      </template>
    </div>
  </div>
</template>
