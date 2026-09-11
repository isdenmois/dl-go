<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { computed, ref } from 'vue'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { config } = storeToRefs(store)

const custom = ref('')

const selectedValue = computed(() => {
  const limit = config.value.speed_limit_mbps
  return limit === -1 ? '-1' : String(limit)
})

function applyCustom() {
  const v = Number(custom.value)
  store.setSpeed(Number.isFinite(v) && v >= 0 ? v : -1)
  custom.value = ''
}
</script>

<template>
  <div class="flex flex-wrap items-center gap-2">
    <label for="speed-select" class="text-[13px] text-muted">Speed</label>
    <select
      id="speed-select"
      :value="selectedValue"
      class="rounded-lg border border-border bg-panel2 px-3 py-2 text-text"
    >
      <option value="-1">Unlimited</option>
      <option v-for="p in config.speed_presets" :key="p" :value="String(p)">{{ p }} MB/s</option>
    </select>
    <input
      v-model="custom"
      type="number"
      min="0"
      step="0.5"
      placeholder="custom"
      class="w-[90px] rounded-lg border border-border bg-panel2 px-3 py-2 text-text"
    >
    <button
      type="button"
      class="rounded-lg border border-border bg-transparent px-3 py-2 text-text hover:border-accent"
      @click="applyCustom"
    >
      Apply
    </button>
    <div class="flex flex-wrap gap-1.5">
      <button
        v-for="p in config.speed_presets"
        :key="`chip-${p}`"
        type="button"
        :class="
          p === config.speed_limit_mbps
            ? 'rounded-full border border-accent2 bg-accent2 px-2.5 py-1 text-xs text-white'
            : 'rounded-full border border-border bg-panel2 px-2.5 py-1 text-xs text-text hover:border-accent'
        "
        @click="store.setSpeed(p)"
      >
        {{ p }}
      </button>
    </div>
  </div>
</template>
