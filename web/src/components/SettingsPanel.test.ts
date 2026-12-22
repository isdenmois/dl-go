import userEvent from '@testing-library/user-event'
import { render, screen } from '@testing-library/vue'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { useDownloadsStore } from '../stores/downloads'
import { installMockFetch, jsonRes } from '../test/mockFetch'
import type { Config } from '../types'
import SettingsPanel from './SettingsPanel.vue'

function renderWithConfig(cfg: Partial<Config>) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useDownloadsStore()
  Object.assign(store.config, cfg)
  return render(SettingsPanel, { global: { plugins: [pinia] } })
}

function mockConfigPatches() {
  return installMockFetch((url, opts) => {
    if (url === '/api/config' && opts?.method === 'PATCH') return jsonRes({})
    if (url === '/api/downloads') return jsonRes([])
    if (url === '/api/config') return jsonRes({})
    return jsonRes({})
  })
}

describe('SettingsPanel', () => {
  it('inputs initialize from store.config, delay in seconds', async () => {
    // arrange
    renderWithConfig({ max_retries: 5, retry_base_delay_ms: 2000 })
    await nextTick()

    // assert
    expect((screen.getByLabelText('Max retries') as HTMLInputElement).value).toBe('5')
    expect((screen.getByLabelText('Retry base delay (s)') as HTMLInputElement).value).toBe('2')
  })

  it('Save is disabled until something changes', () => {
    // arrange
    renderWithConfig({ max_retries: 5, retry_base_delay_ms: 2000 })

    // assert
    expect(screen.getByRole('button', { name: 'Save config' })).toBeDisabled()
    expect(screen.queryByText('Unsaved changes')).not.toBeInTheDocument()
  })

  it('filling both and clicking Save issues PATCH /api/config with seconds converted to ms', async () => {
    // arrange
    const user = userEvent.setup()
    const fn = mockConfigPatches()
    renderWithConfig({ max_retries: 5, retry_base_delay_ms: 2000 })
    const retries = screen.getByLabelText('Max retries') as HTMLInputElement
    const delay = screen.getByLabelText('Retry base delay (s)') as HTMLInputElement

    // act
    await user.clear(retries)
    await user.type(retries, '9')
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument()
    await user.clear(delay)
    await user.type(delay, '30')
    await user.click(screen.getByRole('button', { name: 'Save config' }))

    // assert
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/config',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ max_retries: 9, retry_base_delay_ms: 30000 }),
        }),
      )
    })
    // saved state collapses the dirty indicator
    await vi.waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save config' })).toBeDisabled()
    })
  })

  it('Discard restores the stored config and disables Save again', async () => {
    // arrange
    const user = userEvent.setup()
    mockConfigPatches()
    renderWithConfig({ max_retries: 5, retry_base_delay_ms: 2000 })

    // act
    await user.type(screen.getByLabelText('Max retries'), '9')
    await user.click(screen.getByRole('button', { name: 'Discard' }))

    // assert
    expect((screen.getByLabelText('Max retries') as HTMLInputElement).value).toBe('5')
    expect(screen.getByRole('button', { name: 'Save config' })).toBeDisabled()
  })
})
