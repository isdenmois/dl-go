<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { onMounted, ref } from 'vue'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { config } = storeToRefs(store)

const maxRetries = ref(0)
const retryBaseDelayMs = ref(0)

onMounted(() => {
  maxRetries.value = config.value.max_retries
  retryBaseDelayMs.value = config.value.retry_base_delay_ms
})

function save() {
  store.saveConfig(Number(maxRetries.value), Number(retryBaseDelayMs.value))
}
</script>

<template>
  <div>
    <div class="grid gap-3 sm:grid-cols-2">
      <div>
        <label for="maxRetries" class="mb-1 block text-xs text-muted">Max retries</label>
        <input
          v-model.number="maxRetries"
          id="maxRetries"
          type="number"
          min="0"
          class="w-full rounded-lg border border-border bg-panel2 px-3 py-2 text-text"
        >
      </div>
      <div>
        <label for="retryBaseDelayMs" class="mb-1 block text-xs text-muted"
          >Retry base delay (ms)</label
        >
        <input
          v-model.number="retryBaseDelayMs"
          id="retryBaseDelayMs"
          type="number"
          min="0"
          class="w-full rounded-lg border border-border bg-panel2 px-3 py-2 text-text"
        >
      </div>
    </div>
    <div class="mt-3">
      <button
        type="button"
        class="rounded-lg border border-accent2 bg-accent2 px-4 py-2 text-white hover:bg-accent"
        @click="save"
      >
        Save config
      </button>
    </div>
  </div>
</template>
