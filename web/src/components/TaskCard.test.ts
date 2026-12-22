import userEvent from '@testing-library/user-event'
import { render, screen } from '@testing-library/vue'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { useDownloadsStore } from '../stores/downloads'
import { installMockFetch, jsonRes } from '../test/mockFetch'
import type { Config, DownloadTask } from '../types'
import TaskCard from './TaskCard.vue'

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

function renderCard(task: DownloadTask, cfg: Partial<Config> = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useDownloadsStore()
  Object.assign(store.config, cfg)
  return render(TaskCard, { props: { task }, global: { plugins: [pinia] } })
}

// Secondary (destructive) actions live behind the overflow menu.
async function openMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: 'More actions' }))
}

describe('TaskCard', () => {
  it('shows Pause plus a menu for a downloading task', async () => {
    // arrange
    const user = userEvent.setup()
    renderCard(makeTask({ status: 'downloading' }))
    expect(screen.getByRole('button', { name: 'Pause' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Resume' })).not.toBeInTheDocument()

    // act
    await openMenu(user)

    // assert
    expect(screen.getByRole('menuitem', { name: 'Cancel' })).toBeInTheDocument()
  })

  it('shows Resume plus a menu for a paused task', async () => {
    // arrange
    const user = userEvent.setup()
    renderCard(makeTask({ status: 'paused' }))
    expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()

    // act
    await openMenu(user)

    // assert
    expect(screen.getByRole('menuitem', { name: 'Cancel' })).toBeInTheDocument()
  })

  it('shows Resume plus a menu for a failed task', async () => {
    // arrange
    const user = userEvent.setup()
    renderCard(makeTask({ status: 'failed' }))
    expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()

    // act
    await openMenu(user)

    // assert
    expect(screen.getByRole('menuitem', { name: 'Cancel' })).toBeInTheDocument()
  })

  it('shows only Cancel in the menu for a pending task', async () => {
    // arrange
    const user = userEvent.setup()
    renderCard(makeTask({ status: 'pending' }))

    // act
    await openMenu(user)

    // assert
    expect(screen.getByRole('menuitem', { name: 'Cancel' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Resume' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Pause' })).not.toBeInTheDocument()
  })

  it('shows only Remove in the menu for a completed task', async () => {
    // arrange
    const user = userEvent.setup()
    renderCard(makeTask({ status: 'completed' }))

    // act
    await openMenu(user)

    // assert
    expect(screen.getByRole('menuitem', { name: 'Remove' })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Cancel' })).not.toBeInTheDocument()
  })

  it('renders the status badge text', () => {
    // arrange
    renderCard(makeTask({ status: 'failed' }))

    // assert
    expect(screen.getByText('failed')).toBeInTheDocument()
  })

  it('only labels pending tasks as queued', () => {
    // arrange
    const { unmount } = renderCard(makeTask({ status: 'paused' }))

    // assert: a paused download is not pretending to be queued
    expect(screen.queryByText('queued')).not.toBeInTheDocument()
    unmount()

    // arrange
    renderCard(makeTask({ status: 'pending' }))

    // assert
    expect(screen.getByText('queued')).toBeInTheDocument()
  })

  it('shows where a completed file was saved', () => {
    // arrange
    renderCard(makeTask({ status: 'completed', filename: 'file.bin', total_size: 0 }), {
      data_dir: '/d',
    })

    // assert
    expect(screen.getByText('/d/file.bin')).toBeInTheDocument()
  })

  it('uses filename as the title when present, else url', () => {
    // arrange
    const { unmount } = renderCard(makeTask({ filename: 'file.bin' }))

    // assert
    expect(screen.getByText('file.bin')).toBeInTheDocument()
    unmount()

    // arrange
    renderCard(makeTask({}))

    // assert: the raw URL stays reachable as a link
    expect(screen.getByRole('link', { name: 'http://example.com/file.bin' })).toBeInTheDocument()
  })

  it('renders a progress bar when total_size > 0', () => {
    // arrange
    renderCard(makeTask({ total_size: 1000, size: 500 }))

    // assert
    expect(screen.getByTestId('progress')).toBeInTheDocument()
  })

  it('renders an indeterminate progress bar while downloading with unknown size', () => {
    // arrange
    renderCard(makeTask({ status: 'downloading', total_size: 0, size: 0 }))

    // assert
    expect(screen.getByTestId('progress')).toBeInTheDocument()
  })

  it('hides the progress bar for a non-downloading task with unknown size', () => {
    // arrange
    renderCard(makeTask({ status: 'pending', total_size: 0, size: 0 }))

    // assert
    expect(screen.queryByTestId('progress')).not.toBeInTheDocument()
  })

  it('Cancel asks for confirmation before deleting', async () => {
    // arrange
    const user = userEvent.setup()
    const fn = installMockFetch((url, opts) => {
      if (url === '/api/downloads/t1' && opts?.method === 'DELETE') return jsonRes({})
      if (url === '/api/downloads') return jsonRes([])
      if (url === '/api/config') return jsonRes({})
      return jsonRes({})
    })
    renderCard(makeTask({ status: 'downloading' }))

    // act
    await openMenu(user)
    await user.click(screen.getByRole('menuitem', { name: 'Cancel' }))

    // assert: nothing deleted yet, confirm step shown
    expect(fn).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Yes, cancel' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Keep' })).toBeInTheDocument()

    // act: back out
    await user.click(screen.getByRole('button', { name: 'Keep' }))
    expect(screen.getByRole('button', { name: 'More actions' })).toBeInTheDocument()

    // act: confirm
    await openMenu(user)
    await user.click(screen.getByRole('menuitem', { name: 'Cancel' }))
    await user.click(screen.getByRole('button', { name: 'Yes, cancel' }))

    // assert
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/downloads/t1',
        expect.objectContaining({ method: 'DELETE' }),
      )
    })
  })

  it('Remove on a completed task asks for confirmation', async () => {
    // arrange
    const user = userEvent.setup()
    renderCard(makeTask({ status: 'completed', total_size: 0 }))

    // act
    await openMenu(user)
    await user.click(screen.getByRole('menuitem', { name: 'Remove' }))

    // assert
    expect(screen.getByRole('button', { name: 'Yes, remove' })).toBeInTheDocument()
    expect(screen.getByText('Remove from the list and delete the file?')).toBeInTheDocument()
  })

  it('shows ETA for a downloading task with speed and known total', () => {
    // arrange
    const mib = 1024 * 1024
    renderCard(
      makeTask({ status: 'downloading', total_size: 100 * mib, size: 50 * mib, speed_mbps: 1 }),
    )

    // assert
    expect(screen.getByTestId('eta')).toHaveTextContent('50s')
  })

  it('hides ETA when speed is 0 or status is not downloading', () => {
    // arrange
    const { unmount } = renderCard(makeTask({ status: 'downloading', speed_mbps: 0 }))

    // assert
    expect(screen.queryByTestId('eta')).not.toBeInTheDocument()
    unmount()

    // arrange
    renderCard(makeTask({ status: 'paused', speed_mbps: 2 }))

    // assert
    expect(screen.queryByTestId('eta')).not.toBeInTheDocument()
  })

  it('clicking Pause issues POST /api/downloads/{id}/pause', async () => {
    // arrange
    const user = userEvent.setup()
    const fn = installMockFetch((url, opts) => {
      if (url === '/api/downloads/t1/pause' && opts?.method === 'POST') return jsonRes({})
      if (url === '/api/downloads') return jsonRes([])
      if (url === '/api/config') return jsonRes({})
      return jsonRes({})
    })
    renderCard(makeTask({ status: 'downloading' }))

    // act
    await user.click(screen.getByRole('button', { name: 'Pause' }))

    // assert
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/downloads/t1/pause',
        expect.objectContaining({ method: 'POST' }),
      )
    })
  })
})
