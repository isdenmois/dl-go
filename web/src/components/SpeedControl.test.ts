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
  it('select offers Unlimited and the configured presets', () => {
    // arrange
    renderWithConfig({ speed_presets: [3, 5, 8] })
    const select = screen.getByRole('combobox')
    const labels = Array.from(select.querySelectorAll('option')).map((o) => o.textContent)

    // assert
    expect(labels).toContain('Unlimited')
    expect(labels).toContain('3 MB/s')
    expect(labels).toContain('5 MB/s')
    expect(labels).toContain('8 MB/s')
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

  it('custom input + Apply sends the typed value', async () => {
    // arrange
    const user = userEvent.setup()
    const fn = mockConfigPatches()
    renderWithConfig({ speed_presets: [3, 5, 8] })

    // act
    await user.type(screen.getByPlaceholderText('custom'), '7.5')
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
})
