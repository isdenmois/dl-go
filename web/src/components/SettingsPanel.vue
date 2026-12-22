<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { ref, watch } from 'vue'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { config } = storeToRefs(store)

// The backend stores milliseconds; people think in seconds, so the field
// speaks seconds and converts on save.
const maxRetries = ref(0)
const retryBaseSec = ref(0)

// Sync from the store as soon as the real config arrives (the initial fetch
// resolves after mount), but never clobber edits the user has already made.
const dirty = ref(false)

function syncFromConfig() {
  maxRetries.value = config.value.max_retries
  retryBaseSec.value = config.value.retry_base_delay_ms / 1000
}

watch(
  config,
  (c) => {
    if (!dirty.value) {
      maxRetries.value = c.max_retries
      retryBaseSec.value = c.retry_base_delay_ms / 1000
    }
  },
  { immediate: true },
)

function markDirty() {
  dirty.value = true
}

async function save() {
  if (await store.saveConfig(Number(maxRetries.value), Number(retryBaseSec.value) * 1000)) {
    dirty.value = false
  }
}

function discard() {
  dirty.value = false
  syncFromConfig()
}
</script>

<template>
  <div>
    <div class="grid gap-4 sm:grid-cols-2">
      <div>
        <label for="maxRetries" class="mb-1 block text-xs font-medium text-muted">
          Max retries
        </label>
        <input
          v-model.number="maxRetries"
          id="maxRetries"
          type="number"
          min="0"
          class="w-full rounded-lg border border-border bg-panel2 px-3 py-2 font-mono text-base text-text focus:border-accent focus:outline-none sm:text-sm"
          @input="markDirty"
        >
        <p class="m-0 mt-1.5 text-[11px] leading-relaxed text-muted">
          How many times to retry a failed download.
        </p>
      </div>
      <div>
        <label for="retryBaseSec" class="mb-1 block text-xs font-medium text-muted">
          Retry base delay (s)
        </label>
        <input
          v-model.number="retryBaseSec"
          id="retryBaseSec"
          type="number"
          min="0"
          step="0.5"
          class="w-full rounded-lg border border-border bg-panel2 px-3 py-2 font-mono text-base text-text focus:border-accent focus:outline-none sm:text-sm"
          @input="markDirty"
        >
        <p class="m-0 mt-1.5 text-[11px] leading-relaxed text-muted">
          Backoff grows exponentially: base × 2<sup>N−1</sup>.
        </p>
      </div>
    </div>
    <div class="mt-4 flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-border pt-4">
      <button
        type="button"
        :disabled="!dirty"
        class="rounded-lg border border-accent bg-accent px-4 py-2 text-sm font-medium text-ink transition-colors hover:bg-accent2 disabled:cursor-not-allowed disabled:opacity-40"
        @click="save"
      >
        Save config
      </button>
      <span v-if="dirty" class="text-xs text-warn">Unsaved changes</span>
      <button
        v-if="dirty"
        type="button"
        class="rounded-lg border border-border bg-panel px-3 py-2 text-sm font-medium text-muted transition-colors hover:text-text"
        @click="discard"
      >
        Discard
      </button>
      <p class="m-0 min-w-0 flex-1 text-[11px] text-muted">
        Files are stored in
        <code class="break-all rounded bg-panel2 px-1.5 py-0.5 font-mono">{{
          config.data_dir
        }}</code>
      </p>
    </div>
  </div>
</template>
