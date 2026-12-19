<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { ref } from 'vue'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { config } = storeToRefs(store)

const custom = ref('')
// Keep the chip row compact (matters most on narrow screens): the free-form
// input only appears after tapping "Custom…", and collapses again after use.
const showCustom = ref(false)

function applyCustom() {
  // v-model on a number input yields a number (or '' when empty) in Vue 3.5.
  if (custom.value === '') return
  const v = Number(custom.value)
  if (!Number.isFinite(v) || v < 0) return
  store.setSpeed(v)
  custom.value = ''
  showCustom.value = false
}

const chipBase =
  'rounded-full border px-2.5 py-1.5 font-mono text-xs transition-colors sm:px-3 sm:py-1'

function chipClass(active: boolean) {
  return active
    ? `${chipBase} border-accent/50 bg-accent/10 font-semibold text-accent`
    : `${chipBase} border-border bg-panel text-muted hover:border-accent/40 hover:text-text`
}
</script>

<template>
  <!-- biome-ignore lint/a11y/useSemanticElements: fieldset's min-inline-size/border defaults break the flex-wrap chip row; role=group is valid here -->
  <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="Speed limit">
    <button
      type="button"
      :class="chipClass(config.speed_limit_mbps === -1)"
      :aria-pressed="config.speed_limit_mbps === -1"
      title="No speed limit"
      @click="store.setSpeed(-1)"
    >
      No limit
    </button>
    <button
      v-for="p in config.speed_presets"
      :key="p"
      type="button"
      :class="chipClass(p === config.speed_limit_mbps)"
      :aria-pressed="p === config.speed_limit_mbps"
      :title="`Limit to ${p} MB/s`"
      @click="store.setSpeed(p)"
    >
      {{ p }}
    </button>
    <button
      v-if="!showCustom"
      type="button"
      :class="`${chipBase} border-border bg-transparent text-muted hover:border-accent/40 hover:text-text`"
      title="Enter a custom speed limit"
      @click="showCustom = true"
    >
      Custom&hellip;
    </button>
    <template v-else>
      <span class="mx-1 h-4 w-px bg-border" aria-hidden="true"></span>
      <input
        v-model="custom"
        type="number"
        min="0"
        step="0.5"
        placeholder="custom MB/s"
        aria-label="Custom speed limit in MB/s"
        class="w-[110px] rounded-full border border-border bg-panel px-3 py-1.5 font-mono text-xs text-text placeholder:font-sans placeholder:text-muted focus:border-accent focus:outline-none sm:py-1"
        @keydown.enter.prevent="applyCustom"
      >
      <button
        type="button"
        :class="`${chipBase} border-border bg-transparent text-muted hover:border-accent/40 hover:text-text`"
        @click="applyCustom"
      >
        Apply
      </button>
    </template>
  </div>
</template>
