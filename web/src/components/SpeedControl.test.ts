import userEvent from '@testing-library/user-event'
import { render, screen } from '@testing-library/vue'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { useDownloadsStore } from '../stores/downloads'
import { installMockFetch, jsonRes } from '../test/mockFetch'
import type { Config } from '../types'
import SpeedControl from './SpeedControl.vue'

function renderWithConfig(cfg: Partial<Config>) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useDownloadsStore()
  Object.assign(store.config, cfg)
  return render(SpeedControl, { global: { plugins: [pinia] } })
}

function mockConfigPatches() {
  return installMockFetch((url, opts) => {
    if (url === '/api/config' && opts?.method === 'PATCH') return jsonRes({})
    if (url === '/api/downloads') return jsonRes([])
    if (url === '/api/config') return jsonRes({})
    return jsonRes({})
  })
}

describe('SpeedControl', () => {
  it('offers a No limit chip and the configured presets', () => {
    // arrange
    renderWithConfig({ speed_presets: [3, 5, 8] })

    // assert
    expect(screen.getByRole('button', { name: 'No limit' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '3' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '5' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '8' })).toBeInTheDocument()
  })

  it('clicking a preset chip issues PATCH /api/config with { speed_limit_mbps }', async () => {
    // arrange
    const user = userEvent.setup()
    const fn = mockConfigPatches()
    renderWithConfig({ speed_presets: [3, 5, 8], speed_limit_mbps: 3 })

    // act
    await user.click(screen.getByRole('button', { name: '5' }))

    // assert
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/config',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ speed_limit_mbps: 5 }),
        }),
      )
    })
  })

  it('clicking No limit issues PATCH /api/config with -1', async () => {
    // arrange
    const user = userEvent.setup()
    const fn = mockConfigPatches()
    renderWithConfig({ speed_presets: [3, 5, 8], speed_limit_mbps: 5 })

    // act
    await user.click(screen.getByRole('button', { name: 'No limit' }))

    // assert
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/config',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ speed_limit_mbps: -1 }),
        }),
      )
    })
  })

  it('custom input + Apply sends the typed value', async () => {
    // arrange
    const user = userEvent.setup()
    const fn = mockConfigPatches()
    renderWithConfig({ speed_presets: [3, 5, 8] })

    // act: the free-form input is hidden behind the Custom… chip
    expect(screen.queryByPlaceholderText('custom MB/s')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Custom…' }))
    await user.type(screen.getByPlaceholderText('custom MB/s'), '7.5')
    await user.click(screen.getByRole('button', { name: 'Apply' }))

    // assert
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/config',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ speed_limit_mbps: 7.5 }),
        }),
      )
    })
  })

  it('Enter in the custom input sends the typed value', async () => {
    // arrange
    const user = userEvent.setup()
    const fn = mockConfigPatches()
    renderWithConfig({ speed_presets: [3, 5, 8] })

    // act
    await user.click(screen.getByRole('button', { name: 'Custom…' }))
    await user.type(screen.getByPlaceholderText('custom MB/s'), '7.5{Enter}')

    // assert
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/config',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ speed_limit_mbps: 7.5 }),
        }),
      )
    })
  })

  it('marks the active limit with aria-pressed', () => {
    // arrange
    renderWithConfig({ speed_presets: [3, 5, 8], speed_limit_mbps: 5 })

    // assert
    expect(screen.getByRole('button', { name: '5' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: '3' })).toHaveAttribute('aria-pressed', 'false')
  })
})
