<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { config } = storeToRefs(store)

// The limit chips used to live in the sticky header, which made it two or
// three rows tall on phones. One compact trigger now carries the state;
// the chips open in a popover below it.
const open = ref(false)
const custom = ref('')
const showCustom = ref(false)
const root = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)

const label = computed(() =>
  config.value.speed_limit_mbps === -1 ? 'No limit' : `${config.value.speed_limit_mbps} MB/s`,
)

function toggle() {
  open.value = !open.value
  if (open.value) nextTick(() => panel.value?.focus())
}

function close() {
  open.value = false
  showCustom.value = false
}

function onDocPointerDown(e: PointerEvent) {
  if (!root.value?.contains(e.target as Node)) close()
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') close()
}

watch(open, (isOpen) => {
  if (isOpen) {
    document.addEventListener('pointerdown', onDocPointerDown)
    document.addEventListener('keydown', onKeydown)
  } else {
    document.removeEventListener('pointerdown', onDocPointerDown)
    document.removeEventListener('keydown', onKeydown)
  }
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocPointerDown)
  document.removeEventListener('keydown', onKeydown)
})

async function apply(v: number) {
  if (await store.setSpeed(v)) close()
}

function applyCustom() {
  // v-model on a number input yields a number (or '' when empty) in Vue 3.5.
  if (custom.value === '') return
  const v = Number(custom.value)
  if (!Number.isFinite(v) || v < 0) return
  custom.value = ''
  apply(v)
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
  <div ref="root" class="relative">
    <button
      type="button"
      :aria-expanded="open"
      aria-controls="speed-panel"
      aria-label="Speed limit"
      :title="`Speed limit: ${label}`"
      class="flex items-center gap-1.5 rounded-full border border-border bg-panel px-3 py-1.5 font-mono text-xs transition-colors hover:border-accent/40 hover:text-text"
      @click="toggle"
    >
      <span :class="config.speed_limit_mbps === -1 ? 'text-text' : 'font-semibold text-accent'">
        {{ label }}
      </span>
      <svg
        viewBox="0 0 20 20"
        fill="none"
        stroke="currentColor"
        stroke-width="1.8"
        stroke-linecap="round"
        stroke-linejoin="round"
        :class="`h-3 w-3 shrink-0 text-muted transition-transform ${open ? 'rotate-180' : ''}`"
        aria-hidden="true"
      >
        <path d="m5 8 5 5 5-5" />
      </svg>
    </button>

    <!-- biome-ignore lint/a11y/useSemanticElements: a floating popover is not a
         fieldset/form; role=group keeps the chip cluster labelled without
         fieldset's min-inline-size/border defaults breaking the absolute layout -->
    <div
      v-if="open"
      id="speed-panel"
      ref="panel"
      tabindex="-1"
      role="group"
      aria-label="Speed limit"
      class="absolute right-0 top-full z-50 mt-1.5 w-72 rounded-xl border border-border bg-panel p-3 shadow-toast focus:outline-none"
    >
      <div class="flex flex-wrap gap-1.5">
        <button
          type="button"
          :class="chipClass(config.speed_limit_mbps === -1)"
          :aria-pressed="config.speed_limit_mbps === -1"
          title="No speed limit"
          @click="apply(-1)"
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
          @click="apply(p)"
        >
          {{ p }}
        </button>
      </div>
      <div class="mt-2.5 flex items-center gap-1.5 border-t border-border pt-2.5">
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
          <input
            v-model="custom"
            type="number"
            min="0"
            step="0.5"
            placeholder="custom MB/s"
            aria-label="Custom speed limit in MB/s"
            class="w-full min-w-0 rounded-full border border-border bg-panel2 px-3 py-1.5 font-mono text-base text-text placeholder:font-sans placeholder:text-muted focus:border-accent focus:outline-none sm:text-xs"
            @keydown.enter.prevent="applyCustom"
          >
          <button
            type="button"
            :class="`${chipBase} shrink-0 border-border bg-transparent text-muted hover:border-accent/40 hover:text-text`"
            @click="applyCustom"
          >
            Apply
          </button>
        </template>
      </div>
    </div>
  </div>
</template>
