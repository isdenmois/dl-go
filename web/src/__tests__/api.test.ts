import { describe, expect, it } from 'vitest'
import { apiGet, apiPatch, apiPost } from '../lib/api'
import { installMockFetch, jsonRes } from '../test/mockFetch'

describe('api', () => {
  it('apiGet returns parsed JSON and calls fetch with GET', async () => {
    const fn = installMockFetch(() => jsonRes({ ok: true }))
    const res = await apiGet<{ ok: boolean }>('/api/downloads')
    expect(res).toEqual({ ok: true })
    expect(fn).toHaveBeenCalledTimes(1)
    const [url, opts] = fn.mock.calls[0]
    expect(url).toBe('/api/downloads')
    expect(opts?.method).toBe('GET')
  })

  it('apiPost serializes the body as JSON with Content-Type application/json', async () => {
    const fn = installMockFetch(() => jsonRes({ added: [], errors: [] }))
    await apiPost('/api/downloads', { urls: ['http://a'] })
    const [url, opts] = fn.mock.calls[0]
    expect(url).toBe('/api/downloads')
    expect(opts?.method).toBe('POST')
    expect(opts?.headers).toMatchObject({ 'Content-Type': 'application/json' })
    expect(opts?.body).toBe(JSON.stringify({ urls: ['http://a'] }))
  })

  it('apiPatch serializes the body as JSON with Content-Type application/json', async () => {
    const fn = installMockFetch(() => jsonRes({}))
    await apiPatch('/api/config', { speed_limit_mbps: 5 })
    const [url, opts] = fn.mock.calls[0]
    expect(url).toBe('/api/config')
    expect(opts?.method).toBe('PATCH')
    expect(opts?.headers).toMatchObject({ 'Content-Type': 'application/json' })
    expect(opts?.body).toBe(JSON.stringify({ speed_limit_mbps: 5 }))
  })

  it('throws an Error carrying the JSON error message on a non-ok JSON response', async () => {
    installMockFetch(() => jsonRes({ error: 'task not found' }, 404))
    await expect(apiGet('/api/downloads')).rejects.toThrow('task not found')
  })

  it('throws with the raw body on a non-ok non-JSON response', async () => {
    installMockFetch(() => new Response('not found', { status: 404 }))
    await expect(apiGet('/api/downloads')).rejects.toThrow('not found')
  })

  it('throws HTTP <status> on a non-ok empty response', async () => {
    installMockFetch(() => new Response('', { status: 500 }))
    await expect(apiGet('/api/downloads')).rejects.toThrow('HTTP 500')
  })
})
