import { describe, expect, it } from 'vitest'
import { installMockFetch, jsonRes } from '../test/mockFetch'
import { apiGet, apiPatch, apiPost } from './api'

describe('api', () => {
  it('apiGet returns parsed JSON and calls fetch with GET', async () => {
    // arrange
    const fn = installMockFetch(() => jsonRes({ ok: true }))

    // act
    const res = await apiGet<{ ok: boolean }>('/api/downloads')

    // assert
    expect(res).toEqual({ ok: true })
    expect(fn).toHaveBeenCalledTimes(1)
    const [url, opts] = fn.mock.calls[0]
    expect(url).toBe('/api/downloads')
    expect(opts?.method).toBe('GET')
  })

  it('apiPost serializes the body as JSON with Content-Type application/json', async () => {
    // arrange
    const fn = installMockFetch(() => jsonRes({ added: [], errors: [] }))

    // act
    await apiPost('/api/downloads', { urls: ['http://a'] })

    // assert
    const [url, opts] = fn.mock.calls[0]
    expect(url).toBe('/api/downloads')
    expect(opts?.method).toBe('POST')
    expect(opts?.headers).toMatchObject({ 'Content-Type': 'application/json' })
    expect(opts?.body).toBe(JSON.stringify({ urls: ['http://a'] }))
  })

  it('apiPatch serializes the body as JSON with Content-Type application/json', async () => {
    // arrange
    const fn = installMockFetch(() => jsonRes({}))

    // act
    await apiPatch('/api/config', { speed_limit_mbps: 5 })

    // assert
    const [url, opts] = fn.mock.calls[0]
    expect(url).toBe('/api/config')
    expect(opts?.method).toBe('PATCH')
    expect(opts?.headers).toMatchObject({ 'Content-Type': 'application/json' })
    expect(opts?.body).toBe(JSON.stringify({ speed_limit_mbps: 5 }))
  })

  it('throws an Error carrying the JSON error message on a non-ok JSON response', async () => {
    // arrange
    installMockFetch(() => jsonRes({ error: 'task not found' }, 404))

    // act + assert
    await expect(apiGet('/api/downloads')).rejects.toThrow('task not found')
  })

  it('throws with the raw body on a non-ok non-JSON response', async () => {
    // arrange
    installMockFetch(() => new Response('not found', { status: 404 }))

    // act + assert
    await expect(apiGet('/api/downloads')).rejects.toThrow('not found')
  })

  it('throws HTTP <status> on a non-ok empty response', async () => {
    // arrange
    installMockFetch(() => new Response('', { status: 500 }))

    // act + assert
    await expect(apiGet('/api/downloads')).rejects.toThrow('HTTP 500')
  })
})
