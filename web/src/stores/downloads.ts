import { defineStore } from 'pinia'
import { apiDel, apiGet, apiPatch, apiPost } from '../lib/api'
import type { AddResult, Config, DownloadTask } from '../types'

const STATUS_ORDER: Record<string, number> = {
  downloading: 0,
  pending: 1,
  paused: 2,
  failed: 3,
  completed: 4,
}
const ACTIVE = new Set(['downloading', 'pending', 'failed'])

export type ToastTone = 'info' | 'ok' | 'err'

export const useDownloadsStore = defineStore('downloads', {
  state: () => ({
    tasks: [] as DownloadTask[],
    config: {
      speed_limit_mbps: 10,
      max_retries: 8,
      retry_base_delay_ms: 10000,
      speed_presets: [3, 5, 8, 10],
    } as Config,
    toast: '',
    toastTone: 'info' as ToastTone,
    toastTimer: undefined as number | undefined,
    pollTimer: undefined as number | undefined,
  }),
  getters: {
    sortedTasks: (s) =>
      [...s.tasks].sort((a, b) => {
        const group = (STATUS_ORDER[a.status] ?? 9) - (STATUS_ORDER[b.status] ?? 9)
        // Within a status group, newest first: UUIDv7 ids sort by creation
        // time, so a plain descending string compare is newest-added first.
        return group !== 0 ? group : a.id > b.id ? -1 : a.id < b.id ? 1 : 0
      }),
    active: (s) => s.tasks.some((t) => ACTIVE.has(t.status)),
    pollInterval: (s) => (s.tasks.some((t) => ACTIVE.has(t.status)) ? 1000 : 15000),
  },
  actions: {
    startPolling() {
      this.stopPolling()
      this.pollTimer = window.setTimeout(() => this.refresh(), this.pollInterval)
    },
    stopPolling() {
      if (this.pollTimer !== undefined) {
        window.clearTimeout(this.pollTimer)
        this.pollTimer = undefined
      }
    },
    showToast(msg: string, tone: ToastTone = 'info') {
      this.toast = msg
      this.toastTone = tone
      if (this.toastTimer) window.clearTimeout(this.toastTimer)
      this.toastTimer = window.setTimeout(() => {
        this.toast = ''
      }, 2200)
    },
    async refresh() {
      try {
        this.tasks = await apiGet<DownloadTask[]>('/api/downloads')
      } catch {
        /* keep last view on transient errors */
      }
      // reset the poll timer: next poll a full interval from now, computed
      // from freshly updated tasks (1s active / 15s idle)
      if (this.pollTimer !== undefined) this.startPolling()
    },
    async refreshConfig() {
      try {
        const cfg = await apiGet<Config>('/api/config')
        if (cfg && Object.keys(cfg).length) this.config = cfg
      } catch {
        /* keep last config on transient errors */
      }
    },
    async addUrls(urls: string[]) {
      try {
        const res = await apiPost<AddResult>('/api/downloads', { urls })
        if (res.added.length) this.showToast(`Added ${res.added.length} download(s)`, 'ok')
        if (res.errors.length) this.showToast(res.errors.join('; '), 'err')
        await this.refresh()
      } catch (e) {
        this.showToast(`Add failed: ${(e as Error).message}`, 'err')
      }
    },
    async pause(id: string) {
      try {
        await apiPost(`/api/downloads/${encodeURIComponent(id)}/pause`)
        await this.refresh()
      } catch (e) {
        this.showToast(`Pause failed: ${(e as Error).message}`, 'err')
      }
    },
    async resume(id: string) {
      try {
        await apiPost(`/api/downloads/${encodeURIComponent(id)}/resume`)
        await this.refresh()
      } catch (e) {
        this.showToast(`Resume failed: ${(e as Error).message}`, 'err')
      }
    },
    async cancel(id: string) {
      try {
        await apiDel(`/api/downloads/${encodeURIComponent(id)}`)
        await this.refresh()
      } catch (e) {
        this.showToast(`Cancel failed: ${(e as Error).message}`, 'err')
      }
    },
    async setSpeed(mbps: number) {
      try {
        await apiPatch('/api/config', { speed_limit_mbps: mbps })
        this.showToast(`Speed limit: ${mbps} MB/s`, 'ok')
        await this.refresh()
        await this.refreshConfig()
      } catch (e) {
        this.showToast(`Failed: ${(e as Error).message}`, 'err')
      }
    },
    async saveConfig(maxRetries: number, retryBaseDelayMs: number) {
      try {
        await apiPatch('/api/config', {
          max_retries: maxRetries,
          retry_base_delay_ms: retryBaseDelayMs,
        })
        this.showToast('Config saved', 'ok')
        await this.refresh()
        await this.refreshConfig()
      } catch (e) {
        this.showToast(`Save failed: ${(e as Error).message}`, 'err')
      }
    },
  },
})
