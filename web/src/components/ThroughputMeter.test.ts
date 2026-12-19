import { render, screen } from '@testing-library/vue'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { useDownloadsStore } from '../stores/downloads'
import type { DownloadTask } from '../types'
import ThroughputMeter from './ThroughputMeter.vue'

function makeTask(over: Partial<DownloadTask> = {}): DownloadTask {
  return {
    id: 't1',
    url: 'http://example.com/file.bin',
    status: 'downloading',
    retries: 0,
    size: 0,
    duration_ms: 0,
    speed_mbps: 0,
    total_size: 1000,
    ...over,
  }
}

function renderMeter(tasks: DownloadTask[], speedLimit: number) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useDownloadsStore()
  store.tasks = tasks
  store.config.speed_limit_mbps = speedLimit
  return render(ThroughputMeter, { global: { plugins: [pinia] } })
}

describe('ThroughputMeter', () => {
  it('reads the combined speed of downloading tasks against the limit', () => {
    // arrange
    renderMeter(
      [
        makeTask({ status: 'downloading', speed_mbps: 12.4 }),
        makeTask({ status: 'downloading', speed_mbps: 3.1 }),
        makeTask({ status: 'paused', speed_mbps: 9 }),
      ],
      20,
    )

    // assert: only downloading tasks count
    expect(
      screen.getByRole('img', { name: '15.5 megabytes per second of 20 MB/s limit' }),
    ).toBeInTheDocument()
  })

  it('says idle when nothing is downloading', () => {
    // arrange
    renderMeter([makeTask({ status: 'pending', speed_mbps: 0 })], -1)

    // assert
    expect(screen.getByRole('img', { name: '0.0 megabytes per second' })).toBeInTheDocument()
  })
})
