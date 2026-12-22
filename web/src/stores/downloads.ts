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
    toastSticky: false,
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
    // Sticky toasts (errors that lose information, like rejected URLs) stay
    // until dismissed; informational ones fade after 2.2s.
    showToast(msg: string, tone: ToastTone = 'info', sticky = false) {
      this.toast = msg
      this.toastTone = tone
      this.toastSticky = sticky
      if (this.toastTimer) window.clearTimeout(this.toastTimer)
      if (!sticky) {
        this.toastTimer = window.setTimeout(() => {
          this.toast = ''
        }, 2200)
      }
    },
    hideToast() {
      if (this.toastTimer) window.clearTimeout(this.toastTimer)
      this.toastTimer = undefined
      this.toast = ''
      this.toastSticky = false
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
        // Rejected URLs are data the user still needs: keep them on screen
        // until dismissed instead of fading in 2.2s.
        if (res.errors.length) this.showToast(res.errors.join('; '), 'err', true)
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
    // Returns whether the PATCH landed, so callers can close transient UI
    // (the speed popover) only on success.
    async setSpeed(mbps: number): Promise<boolean> {
      try {
        await apiPatch('/api/config', { speed_limit_mbps: mbps })
        this.showToast(`Speed limit: ${mbps} MB/s`, 'ok')
        await this.refresh()
        await this.refreshConfig()
        return true
      } catch (e) {
        this.showToast(`Failed: ${(e as Error).message}`, 'err')
        return false
      }
    },
    async saveConfig(maxRetries: number, retryBaseDelayMs: number): Promise<boolean> {
      try {
        await apiPatch('/api/config', {
          max_retries: maxRetries,
          retry_base_delay_ms: retryBaseDelayMs,
        })
        this.showToast('Config saved', 'ok')
        await this.refresh()
        await this.refreshConfig()
        return true
      } catch (e) {
        this.showToast(`Save failed: ${(e as Error).message}`, 'err')
        return false
      }
    },
    // One confirmation for the whole completed backlog instead of one per card.
    async removeCompleted(): Promise<void> {
      const ids = this.tasks.filter((t) => t.status === 'completed').map((t) => t.id)
      if (!ids.length) return
      const results = await Promise.allSettled(
        ids.map((id) => apiDel(`/api/downloads/${encodeURIComponent(id)}`)),
      )
      const failed = results.filter((r) => r.status === 'rejected').length
      if (failed) {
        this.showToast(
          `Removed ${ids.length - failed} of ${ids.length} completed downloads`,
          'err',
          true,
        )
      } else {
        this.showToast(`Removed ${ids.length} completed download${ids.length > 1 ? 's' : ''}`, 'ok')
      }
      await this.refresh()
    },
  },
})
