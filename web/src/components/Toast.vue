<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { toast } = storeToRefs(store)
</script>

<template>
  <div
    v-if="toast"
    class="fixed bottom-5 left-1/2 z-50 -translate-x-1/2 rounded-lg border border-border bg-panel2 px-4 py-2.5 text-sm text-text"
  >
    {{ toast }}
  </div>
</template>
