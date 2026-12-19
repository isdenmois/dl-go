<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { fmtBytes, fmtDuration } from '../lib/format'
import { useDownloadsStore } from '../stores/downloads'
import type { DownloadTask, TaskStatus } from '../types'

const props = defineProps<{ task: DownloadTask }>()
const store = useDownloadsStore()

// Destructive actions (Cancel/Remove delete the file from disk) need a
// confirm step instead of firing immediately.
const confirming = ref(false)
watch(
  () => props.task.status,
  () => {
    confirming.value = false
  },
)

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

// Downloading with an unknown total size: show motion instead of an empty bar.
const indeterminate = computed(
  () => props.task.status === 'downloading' && props.task.total_size <= 0,
)

const STATUS_STYLES: Record<TaskStatus, { pill: string; dot: string; bar: string }> = {
  downloading: {
    pill: 'border-accent/40 bg-accent/10 text-accent',
    dot: 'bg-accent',
    bar: 'bg-accent',
  },
  pending: { pill: 'border-border bg-panel2 text-muted', dot: 'bg-muted', bar: 'bg-muted' },
  paused: { pill: 'border-warn/40 bg-warn/10 text-warn', dot: 'bg-warn', bar: 'bg-warn' },
  failed: { pill: 'border-err/40 bg-err/10 text-err', dot: 'bg-err', bar: 'bg-err' },
  completed: { pill: 'border-ok/40 bg-ok/10 text-ok', dot: 'bg-ok', bar: 'bg-ok' },
}

const statusStyle = computed(() => STATUS_STYLES[props.task.status])

const cardClass = computed(() => {
  if (props.task.status === 'failed') return 'border-err/40 bg-err/10'
  if (props.task.status === 'completed') return 'border-border/70 bg-panel/60'
  return 'border-border bg-panel'
})

const ghostBtn =
  'rounded-lg border border-border bg-panel px-3 py-2 text-xs font-medium text-muted transition-colors hover:border-muted/60 hover:text-text sm:py-1.5'
</script>

<template>
  <article
    :class="`mb-2.5 rounded-xl border px-4 py-3.5 shadow-panel transition-colors ${cardClass}`"
  >
    <div class="flex items-center gap-3">
      <div class="min-w-0 flex-1">
        <a
          :href="task.url"
          target="_blank"
          rel="noreferrer"
          class="block break-all text-sm font-medium leading-snug text-text hover:text-accent"
          >{{
            title
          }}</a
        >
        <p v-if="task.filename" class="m-0 mt-0.5 truncate font-mono text-[11px] text-muted">
          {{ task.url }}
        </p>
      </div>
      <span
        :class="`inline-flex shrink-0 items-center gap-1.5 rounded-full border px-2.5 py-1 font-mono text-[11px] ${statusStyle.pill}`"
      >
        <span
          :class="`h-1.5 w-1.5 rounded-full ${statusStyle.dot}${task.status === 'downloading' ? ' animate-pulse' : ''}`"
        ></span>
        {{ task.status }}
      </span>
    </div>

    <div
      v-if="task.total_size > 0 || indeterminate"
      data-testid="progress"
      class="mt-3 flex items-center gap-3"
    >
      <div class="h-1.5 flex-1 overflow-hidden rounded-full bg-panel2">
        <div
          v-if="indeterminate"
          class="h-full w-2/5 animate-indeterminate rounded-full bg-accent/70"
        ></div>
        <div
          v-else
          :style="{ width: `${pct}%` }"
          :class="`h-full rounded-full transition-[width] duration-300 ${statusStyle.bar}`"
        ></div>
      </div>
      <span
        v-if="!indeterminate"
        class="w-9 shrink-0 text-right font-mono text-xs tabular-nums text-muted"
        >{{ pct }}%</span
      >
    </div>

    <div
      class="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] tabular-nums text-muted"
    >
      <span>{{ fmtBytes(task.size) }}</span>
      <span v-if="task.total_size > 0">/ {{ fmtBytes(task.total_size) }}</span>
      <span v-if="task.speed_mbps > 0" class="font-medium text-text"
        >{{ task.speed_mbps.toFixed(1) }}
        MB/s</span
      >
      <span v-if="eta" data-testid="eta">{{ eta }} left</span>
      <span v-if="task.retries > 0">retry {{ task.retries }}</span>
      <span v-if="!terminal && task.status !== 'downloading'">queued</span>
    </div>

    <p v-if="task.error" class="m-0 mt-2.5 flex items-start gap-1.5 text-xs text-err">
      <svg
        class="mt-0.5 h-3.5 w-3.5 shrink-0"
        viewBox="0 0 20 20"
        fill="currentColor"
        aria-hidden="true"
      >
        <path
          fill-rule="evenodd"
          d="M8.485 2.495c.673-1.167 2.357-1.167 3.03 0l6.28 10.875c.673 1.167-.17 2.625-1.516 2.625H3.72c-1.347 0-2.189-1.458-1.515-2.625L8.485 2.495ZM10 6a.75.75 0 0 1 .75.75v3.5a.75.75 0 0 1-1.5 0v-3.5A.75.75 0 0 1 10 6Zm0 9a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z"
          clip-rule="evenodd"
        />
      </svg>
      <span class="break-all">{{ task.error }}</span>
    </p>

    <div class="mt-3 flex flex-wrap items-center justify-end gap-2">
      <template v-if="confirming">
        <span class="mr-auto text-xs text-muted">
          {{
            task.status === 'completed'
              ? 'Remove from the list and delete the file?'
              : 'Cancel and delete the partial file?'
          }}
        </span>
        <button
          type="button"
          class="rounded-lg border border-err/50 bg-err/10 px-3 py-2 text-xs font-semibold text-err transition-colors hover:bg-err/20 sm:py-1.5"
          @click="store.cancel(task.id)"
        >
          {{ task.status === 'completed' ? 'Yes, remove' : 'Yes, cancel' }}
        </button>
        <button type="button" :class="`${ghostBtn} hover:text-text`" @click="confirming = false">
          Keep
        </button>
      </template>
      <template v-else>
        <button
          v-if="task.status === 'downloading'"
          type="button"
          :class="`${ghostBtn} hover:border-accent/50 hover:text-text`"
          @click="store.pause(task.id)"
        >
          Pause
        </button>
        <button
          v-if="task.status === 'paused' || task.status === 'failed'"
          type="button"
          class="rounded-lg border border-accent bg-accent px-3 py-2 text-xs font-semibold text-ink transition-colors hover:bg-accent2 sm:py-1.5"
          @click="store.resume(task.id)"
        >
          Resume
        </button>
        <button
          v-if="
            task.status === 'downloading' ||
            task.status === 'paused' ||
            task.status === 'failed' ||
            task.status === 'pending'
          "
          type="button"
          :class="`${ghostBtn} hover:border-err/50 hover:text-err`"
          @click="confirming = true"
        >
          Cancel
        </button>
        <button
          v-if="task.status === 'completed'"
          type="button"
          :class="`${ghostBtn} hover:border-err/50 hover:text-err`"
          @click="confirming = true"
        >
          Remove
        </button>
      </template>
    </div>
  </article>
</template>
