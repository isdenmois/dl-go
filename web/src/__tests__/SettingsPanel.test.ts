import userEvent from '@testing-library/user-event'
import { render, screen } from '@testing-library/vue'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import SettingsPanel from '../components/SettingsPanel.vue'
import { useDownloadsStore } from '../stores/downloads'
import { installMockFetch, jsonRes } from '../test/mockFetch'
import type { Config } from '../types'

function renderWithConfig(cfg: Partial<Config>) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useDownloadsStore()
  Object.assign(store.config, cfg)
  return render(SettingsPanel, { global: { plugins: [pinia] } })
}

describe('SettingsPanel', () => {
  it('inputs initialize from store.config', async () => {
    renderWithConfig({ max_retries: 5, retry_base_delay_ms: 2000 })
    await nextTick()
    expect((screen.getByLabelText('Max retries') as HTMLInputElement).value).toBe('5')
    expect((screen.getByLabelText('Retry base delay (ms)') as HTMLInputElement).value).toBe('2000')
  })

  it('filling both and clicking Save issues PATCH /api/config', async () => {
    const user = userEvent.setup()
    const fn = installMockFetch((url, opts) => {
      if (url === '/api/config' && opts?.method === 'PATCH') return jsonRes({})
      if (url === '/api/downloads') return jsonRes([])
      if (url === '/api/config') return jsonRes({})
      return jsonRes({})
    })
    renderWithConfig({ max_retries: 5, retry_base_delay_ms: 2000 })
    const retries = screen.getByLabelText('Max retries') as HTMLInputElement
    const delay = screen.getByLabelText('Retry base delay (ms)') as HTMLInputElement
    await user.clear(retries)
    await user.type(retries, '9')
    await user.clear(delay)
    await user.type(delay, '3000')
    await user.click(screen.getByRole('button', { name: 'Save config' }))
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/config',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ max_retries: 9, retry_base_delay_ms: 3000 }),
        }),
      )
    })
  })
})
