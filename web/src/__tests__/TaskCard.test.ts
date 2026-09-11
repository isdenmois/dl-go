import userEvent from '@testing-library/user-event'
import { render, screen } from '@testing-library/vue'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import TaskCard from '../components/TaskCard.vue'
import { installMockFetch, jsonRes } from '../test/mockFetch'
import type { DownloadTask } from '../types'

function makeTask(over: Partial<DownloadTask> = {}): DownloadTask {
  return {
    id: 't1',
    url: 'http://example.com/file.bin',
    status: 'downloading',
    retries: 0,
    size: 500,
    duration_ms: 0,
    speed_mbps: 0,
    total_size: 1000,
    ...over,
  }
}

function renderCard(task: DownloadTask) {
  const pinia = createPinia()
  setActivePinia(pinia)
  return render(TaskCard, { props: { task }, global: { plugins: [pinia] } })
}

describe('TaskCard', () => {
  it('shows Pause and Cancel for a downloading task', () => {
    renderCard(makeTask({ status: 'downloading' }))
    expect(screen.getByRole('button', { name: 'Pause' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Resume' })).not.toBeInTheDocument()
  })

  it('shows Resume and Cancel for a paused task', () => {
    renderCard(makeTask({ status: 'paused' }))
    expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeInTheDocument()
  })

  it('shows Resume and Cancel for a failed task', () => {
    renderCard(makeTask({ status: 'failed' }))
    expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeInTheDocument()
  })

  it('shows only Cancel for a pending task', () => {
    renderCard(makeTask({ status: 'pending' }))
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Resume' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Pause' })).not.toBeInTheDocument()
  })

  it('shows only Remove for a completed task', () => {
    renderCard(makeTask({ status: 'completed' }))
    expect(screen.getByRole('button', { name: 'Remove' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Cancel' })).not.toBeInTheDocument()
  })

  it('renders the status badge text', () => {
    renderCard(makeTask({ status: 'failed' }))
    expect(screen.getByText('failed')).toBeInTheDocument()
  })

  it('uses filename as the title when present, else url', () => {
    const { unmount } = renderCard(makeTask({ filename: 'file.bin' }))
    expect(screen.getByText('file.bin')).toBeInTheDocument()
    unmount()
    renderCard(makeTask({}))
    expect(screen.getByText('http://example.com/file.bin')).toBeInTheDocument()
  })

  it('renders a progress bar only when total_size > 0', () => {
    const { unmount } = renderCard(makeTask({ total_size: 1000, size: 500 }))
    expect(screen.getByTestId('progress')).toBeInTheDocument()
    unmount()
    renderCard(makeTask({ total_size: 0, size: 0 }))
    expect(screen.queryByTestId('progress')).not.toBeInTheDocument()
  })

  it('shows ETA for a downloading task with speed and known total', () => {
    const mib = 1024 * 1024
    renderCard(
      makeTask({ status: 'downloading', total_size: 100 * mib, size: 50 * mib, speed_mbps: 1 }),
    )
    expect(screen.getByTestId('eta')).toHaveTextContent('50s')
  })

  it('hides ETA when speed is 0 or status is not downloading', () => {
    const { unmount } = renderCard(makeTask({ status: 'downloading', speed_mbps: 0 }))
    expect(screen.queryByTestId('eta')).not.toBeInTheDocument()
    unmount()
    renderCard(makeTask({ status: 'paused', speed_mbps: 2 }))
    expect(screen.queryByTestId('eta')).not.toBeInTheDocument()
  })

  it('clicking Pause issues POST /api/downloads/{id}/pause', async () => {
    const user = userEvent.setup()
    const fn = installMockFetch((url, opts) => {
      if (url === '/api/downloads/t1/pause' && opts?.method === 'POST') return jsonRes({})
      if (url === '/api/downloads') return jsonRes([])
      if (url === '/api/config') return jsonRes({})
      return jsonRes({})
    })
    renderCard(makeTask({ status: 'downloading' }))
    await user.click(screen.getByRole('button', { name: 'Pause' }))
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/downloads/t1/pause',
        expect.objectContaining({ method: 'POST' }),
      )
    })
  })
})
