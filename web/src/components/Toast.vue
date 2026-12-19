<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { computed } from 'vue'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { toast, toastTone } = storeToRefs(store)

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
  </div>
</template>
