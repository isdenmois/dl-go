<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import SettingsPanel from './components/SettingsPanel.vue'
import SpeedControl from './components/SpeedControl.vue'
import TaskCard from './components/TaskCard.vue'
import Toast from './components/Toast.vue'
import { useDownloadsStore } from './stores/downloads'

const store = useDownloadsStore()
const { sortedTasks } = storeToRefs(store)

const urlInput = ref('')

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

onMounted(async () => {
  await store.refresh()
  await store.refreshConfig()
  store.startPolling()
})

onBeforeUnmount(() => {
  store.stopPolling()
})
</script>

<template>
  <div class="min-h-screen bg-bg text-text">
    <header class="flex flex-wrap items-center gap-4 border-b border-border bg-panel px-6 py-4">
      <h1 class="m-0 text-lg font-semibold tracking-wide">
        dl<span class="text-accent">-go</span>
      </h1>
      <div class="ml-auto">
        <SpeedControl />
      </div>
    </header>

    <main class="mx-auto max-w-[960px] p-6">
      <form class="mb-5 flex flex-col gap-2 sm:flex-row" @submit.prevent="submit">
        <textarea
          v-model="urlInput"
          rows="2"
          placeholder="Add URL(s) — one per line"
          autocomplete="off"
          spellcheck="false"
          class="flex-1 resize-y rounded-lg border border-border bg-panel2 px-3 py-2.5 text-text"
        ></textarea>
        <button
          type="submit"
          class="rounded-lg border border-accent2 bg-accent2 px-4 py-2.5 text-white hover:bg-accent"
        >
          Add
        </button>
      </form>

      <div class="mb-3 mt-6 text-xs uppercase tracking-wider text-muted">
        Downloads ({{ sortedTasks.length }})
      </div>
      <div>
        <div v-if="!sortedTasks.length" class="py-10 text-center text-muted">
          No downloads. Add a URL above to get started.
        </div>
        <TaskCard v-for="t in sortedTasks" :key="t.id" :task="t" />
      </div>

      <div class="mb-3 mt-6 text-xs uppercase tracking-wider text-muted">Settings</div>
      <SettingsPanel />
    </main>

    <Toast />
  </div>
</template>
