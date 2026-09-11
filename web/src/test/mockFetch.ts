import { vi } from 'vitest'
import { setFetchImpl } from '../lib/api'

export function installMockFetch(
  handler: (url: string, opts?: RequestInit) => Response | Promise<Response>,
) {
  const fn = vi.fn(async (url: string, opts?: RequestInit) => handler(url, opts))
  setFetchImpl(fn)
  return fn
}

export const jsonRes = (v: unknown, status = 200) =>
  new Response(JSON.stringify(v), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
