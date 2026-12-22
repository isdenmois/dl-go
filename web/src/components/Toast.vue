<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { computed } from 'vue'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { toast, toastTone, toastSticky } = storeToRefs(store)

const toneClass = computed(() => {
  switch (toastTone.value) {
    case 'ok':
      return 'border-ok/40'
    case 'err':
      return 'border-err/40'
    default:
      return 'border-border'
  }
})

const dotClass = computed(() => {
  switch (toastTone.value) {
    case 'ok':
      return 'bg-ok'
    case 'err':
      return 'bg-err'
    default:
      return 'bg-accent'
  }
})
</script>

<template>
  <div
    v-if="toast"
    role="status"
    aria-live="polite"
    :class="`fixed bottom-5 left-1/2 z-50 flex max-w-[90vw] -translate-x-1/2 animate-toast-in items-center gap-2 rounded-full border bg-panel px-4 py-2 text-sm text-text shadow-toast ${toneClass}`"
  >
    <span :class="`h-1.5 w-1.5 shrink-0 rounded-full ${dotClass}`"></span>
    <span class="break-all">{{ toast }}</span>
    <button
      v-if="toastSticky"
      type="button"
      aria-label="Dismiss"
      class="-mr-1 ml-1 shrink-0 rounded-full p-1 text-muted transition-colors hover:text-text"
      @click="store.hideToast()"
    >
      <svg
        viewBox="0 0 20 20"
        fill="none"
        stroke="currentColor"
        stroke-width="1.8"
        stroke-linecap="round"
        class="h-3.5 w-3.5"
        aria-hidden="true"
      >
        <path d="m5 5 10 10M15 5 5 15" />
      </svg>
    </button>
  </div>
</template>
