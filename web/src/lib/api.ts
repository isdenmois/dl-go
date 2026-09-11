import wretch from 'wretch'

type FetchLike = (url: string, opts: RequestInit) => Promise<Response>

let client = wretch().fetchPolyfill(fetch)

/** Test seam: swap the underlying fetch (e.g. a mock in Vitest). */
export function setFetchImpl(f: FetchLike) {
  client = wretch().fetchPolyfill(f)
}

function toApiError(e: unknown): Error {
  if (e instanceof Error && typeof (e as { status?: unknown }).status === 'number') {
    const err = e as Error & { status: number }
    let msg = `HTTP ${err.status}`
    try {
      const body = JSON.parse(err.message)
      if (body && typeof body === 'object' && typeof body.error === 'string') msg = body.error
      else if (err.message) msg = err.message.slice(0, 200)
    } catch {
      if (err.message) msg = err.message.slice(0, 200)
    }
    return new Error(msg)
  }
  return e instanceof Error ? e : new Error(String(e))
}

export async function apiGet<T>(path: string): Promise<T> {
  try {
    return await client.get(path).json<T>()
  } catch (e) {
    throw toApiError(e)
  }
}

export async function apiPost<T>(path: string, body?: unknown): Promise<T> {
  try {
    return await client.post(body, path).json<T>()
  } catch (e) {
    throw toApiError(e)
  }
}

export async function apiPatch<T>(path: string, body?: unknown): Promise<T> {
  try {
    return await client.patch(body, path).json<T>()
  } catch (e) {
    throw toApiError(e)
  }
}

export async function apiDel<T>(path: string): Promise<T> {
  try {
    return await client.delete(path).json<T>()
  } catch (e) {
    throw toApiError(e)
  }
}
