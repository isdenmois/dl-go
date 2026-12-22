<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import SettingsPanel from './components/SettingsPanel.vue'
import SpeedControl from './components/SpeedControl.vue'
import TaskCard from './components/TaskCard.vue'
import ThroughputMeter from './components/ThroughputMeter.vue'
import Toast from './components/Toast.vue'
import { useDownloadsStore } from './stores/downloads'
import type { TaskStatus } from './types'

const store = useDownloadsStore()
const { sortedTasks, config } = storeToRefs(store)

const urlInput = ref('')
const urlInputEl = ref<HTMLTextAreaElement | null>(null)

// --- list filtering -------------------------------------------------------

type Filter = 'all' | 'active' | TaskStatus

const FILTERS: { key: Filter; label: string; match: (s: TaskStatus) => boolean }[] = [
  { key: 'all', label: 'all', match: () => true },
  {
    key: 'active',
    label: 'active',
    match: (s) => s === 'downloading' || s === 'pending',
  },
  { key: 'downloading', label: 'downloading', match: (s) => s === 'downloading' },
  { key: 'pending', label: 'queued', match: (s) => s === 'pending' },
  { key: 'paused', label: 'paused', match: (s) => s === 'paused' },
  { key: 'failed', label: 'failed', match: (s) => s === 'failed' },
  { key: 'completed', label: 'completed', match: (s) => s === 'completed' },
]

const filter = ref<Filter>('all')

const visibleTasks = computed(() => {
  const f = FILTERS.find((x) => x.key === filter.value)
  return f ? sortedTasks.value.filter((t) => f.match(t.status)) : sortedTasks.value
})

function countFor(f: Filter): number {
  const m = FILTERS.find((x) => x.key === f)?.match
  return m ? store.tasks.filter((t) => m(t.status)).length : store.tasks.length
}

// Chips only exist while their category is non-empty; when the last task in
// the current view disappears, fall back to All instead of an empty list.
watch([sortedTasks, filter], () => {
  if (filter.value !== 'all' && !visibleTasks.value.length) filter.value = 'all'
})

function toggleFilter(key: Filter) {
  filter.value = filter.value === key ? 'all' : key
}

// --- clearing the completed backlog ---------------------------------------

const clearing = ref(false)
const completedCount = computed(() => countFor('completed'))

// Any change to the task list (including the removal itself) collapses the
// confirm step, so a stale "Yes, clear" can never fire against a new state.
watch(completedCount, () => {
  clearing.value = false
})

async function confirmClearCompleted() {
  clearing.value = false
  await store.removeCompleted()
}

function chipClass(active: boolean) {
  return active
    ? 'border-text bg-text text-panel'
    : 'border-border bg-panel text-muted hover:border-muted/60 hover:text-text'
}

// --- settings summary ------------------------------------------------------

const settingsSummary = computed(() => {
  const c = config.value
  const ms = c.retry_base_delay_ms
  const base = ms >= 1000 ? `${Math.round(ms / 1000)}s` : `${ms}ms`
  return `${c.max_retries} retries, ${base} backoff`
})

// --- adding URLs ------------------------------------------------------------

function submit() {
  const raw = urlInput.value.trim()
  if (!raw) return
  const urls = raw
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean)
  urlInput.value = ''
  store.addUrls(urls)
}

function onKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
    e.preventDefault()
    submit()
  }
}

// "/" focuses the URL box from anywhere that is not already a text field.
function onGlobalKeydown(e: KeyboardEvent) {
  if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey) return
  const el = e.target as HTMLElement | null
  if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable)) return
  e.preventDefault()
  urlInputEl.value?.focus()
}

onMounted(async () => {
  window.addEventListener('keydown', onGlobalKeydown)
  await store.refresh()
  await store.refreshConfig()
  store.startPolling()
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
  store.stopPolling()
})
</script>

<template>
  <div class="min-h-screen bg-bg font-sans text-text">
    <header class="sticky top-0 z-40 border-b border-border bg-bg/85 backdrop-blur">
      <div class="mx-auto flex max-w-3xl flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3 sm:px-6">
        <h1 class="m-0 font-mono text-[15px] font-semibold tracking-tight">
          dl<span class="text-accent">-go</span>
        </h1>
        <span class="h-4 w-px bg-border" aria-hidden="true"></span>
        <ThroughputMeter />
        <div class="ml-auto">
          <SpeedControl />
        </div>
      </div>
    </header>

    <main class="mx-auto max-w-3xl px-4 pb-16 pt-6 sm:px-6">
      <form
        class="rounded-xl border border-border bg-panel p-3 shadow-panel transition-colors focus-within:border-accent/60"
        @submit.prevent="submit"
      >
        <label for="url-input" class="sr-only">Download URLs</label>
        <textarea
          id="url-input"
          ref="urlInputEl"
          v-model="urlInput"
          rows="2"
          placeholder="https://example.com/file.zip — one URL per line"
          autocomplete="off"
          spellcheck="false"
          class="w-full resize-y rounded-lg border border-border bg-panel2 px-3 py-2.5 font-mono text-base text-text placeholder:text-muted focus:border-accent focus:outline-none sm:text-[13px]"
          @keydown="onKeydown"
        ></textarea>
        <div class="mt-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <!-- Keyboard shortcuts are meaningless on touch devices: hidden there
               via the .kbd-hints rule in style.css. -->
          <p class="kbd-hints m-0 text-xs text-muted">
            One URL per line —
            <kbd class="rounded border border-border bg-panel2 px-1 py-0.5 font-mono text-[10px]"
              >Ctrl+Enter</kbd
            >
            to add,
            <kbd class="rounded border border-border bg-panel2 px-1 py-0.5 font-mono text-[10px]"
              >/</kbd
            >
            to focus.
          </p>
          <button
            type="submit"
            :disabled="!urlInput.trim()"
            class="rounded-lg border border-accent bg-accent px-4 py-2 text-sm font-medium text-ink transition-colors hover:bg-accent2 disabled:cursor-not-allowed disabled:opacity-40 max-sm:w-full sm:py-1.5"
          >
            Add
          </button>
        </div>
      </form>

      <div v-if="sortedTasks.length" class="mt-6 flex flex-wrap items-center gap-1.5">
        <button
          v-for="f in FILTERS.filter((x) => x.key === 'all' || countFor(x.key) > 0)"
          :key="f.key"
          type="button"
          :aria-pressed="filter === f.key"
          :class="`rounded-full border px-2.5 py-1 text-xs font-medium transition-colors sm:px-3 sm:py-1 ${chipClass(filter === f.key)}`"
          @click="toggleFilter(f.key)"
        >
          {{ f.label }}
          <span class="ml-1 font-mono tabular-nums opacity-60">{{ countFor(f.key) }}</span>
        </button>
        <span v-if="completedCount" class="ml-auto flex items-center gap-1.5">
          <button
            v-if="!clearing"
            type="button"
            class="rounded-full border border-border bg-panel px-2.5 py-1 text-xs font-medium text-muted transition-colors hover:border-muted/60 hover:text-text sm:px-3 sm:py-1"
            @click="clearing = true"
          >
            clear completed
            <span class="ml-1 font-mono tabular-nums opacity-60">{{ completedCount }}</span>
          </button>
          <template v-else>
            <span class="text-xs text-muted">Delete {{ completedCount }} file(s)?</span>
            <button
              type="button"
              class="rounded-full border border-err/50 bg-err/10 px-2.5 py-1 text-xs font-semibold text-err transition-colors hover:bg-err/20 sm:px-3 sm:py-1"
              @click="confirmClearCompleted"
            >
              Yes, clear
            </button>
            <button
              type="button"
              class="rounded-full border border-border bg-panel px-2.5 py-1 text-xs font-medium text-muted transition-colors hover:text-text sm:px-3 sm:py-1"
              @click="clearing = false"
            >
              Keep
            </button>
          </template>
        </span>
      </div>

      <div class="mt-3">
        <div
          v-if="!sortedTasks.length"
          class="rounded-xl border border-dashed border-border bg-panel/60 px-6 py-12 text-center"
        >
          <svg
            viewBox="0 0 48 48"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            class="mx-auto h-9 w-9 text-muted/50"
            aria-hidden="true"
          >
            <path d="M24 8v18m0 0-7-7m7 7 7-7" />
            <path d="M10 32v4a4 4 0 0 0 4 4h20a4 4 0 0 0 4-4v-4" />
          </svg>
          <p class="m-0 mt-3 text-sm font-medium">Nothing queued yet.</p>
          <p class="m-0 mt-1 text-xs text-muted">
            Paste a link above — interrupted downloads resume on their own.
          </p>
        </div>
        <TaskCard v-for="t in visibleTasks" :key="t.id" :task="t" />
      </div>

      <section class="mt-10">
        <details
          class="group rounded-xl border border-border bg-panel shadow-panel open:shadow-none"
        >
          <summary
            class="flex cursor-pointer list-none items-center gap-3 rounded-xl px-4 py-3 sm:px-5 [&::-webkit-details-marker]:hidden"
          >
            <span class="text-sm font-medium">Settings</span>
            <span class="truncate text-xs text-muted">{{ settingsSummary }}</span>
            <svg
              viewBox="0 0 20 20"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              class="ml-auto h-4 w-4 shrink-0 text-muted transition-transform group-open:rotate-180"
              aria-hidden="true"
            >
              <path d="m5 8 5 5 5-5" />
            </svg>
          </summary>
          <div class="border-t border-border px-4 pb-4 pt-4 sm:px-5">
            <SettingsPanel />
          </div>
        </details>
      </section>
    </main>

    <Toast />
  </div>
</template>
