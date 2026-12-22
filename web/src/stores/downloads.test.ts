import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { installMockFetch, jsonRes } from '../test/mockFetch'
import type { Config, DownloadTask } from '../types'
import { useDownloadsStore } from './downloads'

function task(
  over: Partial<DownloadTask> & { id: string; status: DownloadTask['status'] },
): DownloadTask {
  return {
    url: 'http://x',
    retries: 0,
    size: 0,
    duration_ms: 0,
    speed_mbps: 0,
    total_size: 0,
    ...over,
  }
}

const cfg = (over: Partial<Config> = {}): Config => ({
  data_dir: '/d',
  port: '8080',
  speed_limit_mbps: 5,
  max_retries: 3,
  retry_base_delay_ms: 1000,
  speed_presets: [3, 5],
  ...over,
})

describe('downloads store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('refresh() populates tasks only, not config', async () => {
    // arrange
    const tasks = [task({ id: '1', status: 'downloading' })]
    const config = cfg()
    const fn = installMockFetch((url) => {
      if (url === '/api/downloads') return jsonRes(tasks)
      if (url === '/api/config') return jsonRes(config)
      return jsonRes({})
    })
    const store = useDownloadsStore()

    // act
    await store.refresh()

    // assert
    expect(store.tasks).toEqual(tasks)
    const configCalls = fn.mock.calls.filter(([url]) => url === '/api/config')
    expect(configCalls).toHaveLength(0)
  })

  it('refreshConfig() populates config', async () => {
    // arrange
    const config = cfg()
    installMockFetch((url) => {
      if (url === '/api/config') return jsonRes(config)
      if (url === '/api/downloads') return jsonRes([])
      return jsonRes({})
    })
    const store = useDownloadsStore()

    // act
    await store.refreshConfig()

    // assert
    expect(store.config).toEqual(config)
  })

  it('sortedTasks orders downloading, pending, paused, failed, completed', async () => {
    // arrange
    installMockFetch((url) => {
      if (url === '/api/downloads')
        return jsonRes([
          task({ id: 'c', status: 'completed' }),
          task({ id: 'p', status: 'pending' }),
          task({ id: 'd', status: 'downloading' }),
          task({ id: 'f', status: 'failed' }),
          task({ id: 'pa', status: 'paused' }),
        ])
      if (url === '/api/config') return jsonRes(cfg())
      return jsonRes({})
    })
    const store = useDownloadsStore()

    // act
    await store.refresh()

    // assert
    expect(store.sortedTasks.map((t) => t.id)).toEqual(['d', 'p', 'pa', 'f', 'c'])
  })

  it('sortedTasks keeps status groups, newest id first within a group', async () => {
    // arrange
    installMockFetch((url) => {
      if (url === '/api/downloads')
        return jsonRes([
          task({ id: '01900000-0000-7000-8000-000000000001', status: 'completed' }),
          task({ id: '01900000-0000-7000-8000-000000000003', status: 'completed' }),
          task({ id: '01900000-0000-7000-8000-000000000002', status: 'completed' }),
          task({ id: '01900000-0000-7000-8000-000000000009', status: 'downloading' }),
          task({ id: '01900000-0000-7000-8000-000000000005', status: 'pending' }),
        ])
      if (url === '/api/config') return jsonRes(cfg())
      return jsonRes({})
    })
    const store = useDownloadsStore()

    // act
    await store.refresh()

    // assert
    expect(store.sortedTasks.map((t) => t.id)).toEqual([
      '01900000-0000-7000-8000-000000000009', // downloading
      '01900000-0000-7000-8000-000000000005', // pending
      '01900000-0000-7000-8000-000000000003', // completed, newest first
      '01900000-0000-7000-8000-000000000002',
      '01900000-0000-7000-8000-000000000001',
    ])
  })

  it('refresh() keeps previous state when fetch rejects', async () => {
    // arrange
    const keep = [task({ id: '1', status: 'downloading' })]
    installMockFetch((url) => {
      if (url === '/api/downloads') return jsonRes(keep)
      if (url === '/api/config') return jsonRes(cfg())
      return jsonRes({})
    })
    const store = useDownloadsStore()

    // act
    await store.refresh()

    // assert
    expect(store.tasks).toEqual(keep)

    // arrange
    installMockFetch(() => {
      throw new Error('network down')
    })

    // act
    await store.refresh()

    // assert
    expect(store.tasks).toEqual(keep)
  })

  it('addUrls toasts per-URL errors from the mocked AddResult', async () => {
    // arrange
    installMockFetch((url, opts) => {
      if (url === '/api/downloads' && opts?.method === 'POST')
        return jsonRes({ added: [], errors: ['http://bad: empty URL'] })
      if (url === '/api/downloads') return jsonRes([])
      if (url === '/api/config') return jsonRes(cfg())
      return jsonRes({})
    })
    const store = useDownloadsStore()

    // act
    await store.addUrls(['http://bad'])

    // assert
    expect(store.toast).toContain('http://bad: empty URL')
    // rejected URLs carry information the user must read: sticky until dismissed
    expect(store.toastSticky).toBe(true)
  })

  it('removeCompleted deletes every completed task', async () => {
    // arrange
    const fn = installMockFetch((url, opts) => {
      if (url.startsWith('/api/downloads/') && opts?.method === 'DELETE') return jsonRes({})
      if (url === '/api/downloads')
        return jsonRes([
          task({ id: 'c1', status: 'completed' }),
          task({ id: 'c2', status: 'completed' }),
          task({ id: 'd1', status: 'downloading' }),
        ])
      if (url === '/api/config') return jsonRes(cfg())
      return jsonRes({})
    })
    const store = useDownloadsStore()
    await store.refresh()

    // act
    await store.removeCompleted()

    // assert
    const deletes = fn.mock.calls.filter(([, opts]) => opts?.method === 'DELETE')
    expect(deletes.map(([url]) => url)).toEqual(['/api/downloads/c1', '/api/downloads/c2'])
    expect(store.toast).toContain('Removed 2 completed downloads')
  })

  it('setSpeed issues PATCH /api/config with { speed_limit_mbps }', async () => {
    // arrange
    const fn = installMockFetch((url, opts) => {
      if (url === '/api/config' && opts?.method === 'PATCH') return jsonRes({})
      if (url === '/api/downloads') return jsonRes([])
      if (url === '/api/config') return jsonRes(cfg())
      return jsonRes({})
    })
    const store = useDownloadsStore()

    // act
    await store.setSpeed(7)

    // assert
    const call = fn.mock.calls.find(([, opts]) => opts?.method === 'PATCH')
    expect(call?.[0]).toBe('/api/config')
    expect(call?.[1]?.body).toBe(JSON.stringify({ speed_limit_mbps: 7 }))
  })
})

describe('polling loop', () => {
  function downloadCalls(calls: Array<[string, RequestInit?]>): number {
    return calls.filter(([url]) => url === '/api/downloads').length
  }

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('polls ~1 s while a task is active', async () => {
    // arrange
    const fetchMock = installMockFetch((url) =>
      url === '/api/downloads' ? jsonRes([{ status: 'downloading', id: '1' }]) : jsonRes({}),
    )
    const store = useDownloadsStore()
    await store.refresh()
    store.startPolling()

    // act
    await vi.advanceTimersByTimeAsync(3000)

    // assert
    expect(downloadCalls(fetchMock.mock.calls)).toBeGreaterThanOrEqual(3)
  })

  it('polls ~15 s when idle', async () => {
    // arrange
    const fetchMock = installMockFetch((url) =>
      url === '/api/downloads' ? jsonRes([]) : jsonRes({}),
    )
    const store = useDownloadsStore()
    await store.refresh()
    store.startPolling()

    // act
    await vi.advanceTimersByTimeAsync(3000)

    // assert
    expect(downloadCalls(fetchMock.mock.calls)).toBe(1)
  })

  it('stops after stopPolling', async () => {
    // arrange
    const fetchMock = installMockFetch((url) =>
      url === '/api/downloads' ? jsonRes([{ status: 'downloading', id: '1' }]) : jsonRes({}),
    )
    const store = useDownloadsStore()
    await store.refresh()
    store.startPolling()

    // act
    await vi.advanceTimersByTimeAsync(3000)

    // assert
    expect(downloadCalls(fetchMock.mock.calls)).toBeGreaterThanOrEqual(3)

    // act
    store.stopPolling()
    const before = downloadCalls(fetchMock.mock.calls)
    await vi.advanceTimersByTimeAsync(5000)

    // assert
    expect(downloadCalls(fetchMock.mock.calls)).toBe(before)
  })

  it('manual refresh resets the poll timer', async () => {
    // arrange
    const fetchMock = installMockFetch((url) =>
      url === '/api/downloads' ? jsonRes([{ status: 'downloading', id: '1' }]) : jsonRes({}),
    )
    const store = useDownloadsStore()
    await store.refresh()
    store.startPolling()

    // act
    await vi.advanceTimersByTimeAsync(900)
    await store.refresh() // resets timer: next poll at t=1900, not t=1000
    await vi.advanceTimersByTimeAsync(900)

    // assert
    expect(downloadCalls(fetchMock.mock.calls)).toBe(2)

    // act
    await vi.advanceTimersByTimeAsync(200)

    // assert
    expect(downloadCalls(fetchMock.mock.calls)).toBe(3)
  })

  it('refresh after stopPolling does not restart polling', async () => {
    // arrange
    const fetchMock = installMockFetch((url) =>
      url === '/api/downloads' ? jsonRes([{ status: 'downloading', id: '1' }]) : jsonRes({}),
    )
    const store = useDownloadsStore()
    await store.refresh()
    store.startPolling()
    await vi.advanceTimersByTimeAsync(1000)
    store.stopPolling()

    // act
    const before = downloadCalls(fetchMock.mock.calls)
    await store.refresh()
    await vi.advanceTimersByTimeAsync(3000)

    // assert
    expect(downloadCalls(fetchMock.mock.calls)).toBe(before + 1)
  })
})
