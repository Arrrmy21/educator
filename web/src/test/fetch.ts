import { vi } from 'vitest'

export type Route = (init: RequestInit) => Response | Promise<Response>

export const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

export const apiError = (status: number, code: string, fields?: Record<string, string>) =>
  json(status, { error: { code, message: code, ...(fields && { fields }) } })

export const tokenResponse = (token: string) => json(200, { access_token: token, token_type: 'Bearer', expires_in: 900 })

/** Stubs fetch with handlers keyed by "METHOD /path"; unknown routes fail the test. */
export function mockFetch(routes: Record<string, Route>) {
  const fn = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const key = `${init.method ?? 'GET'} ${String(input)}`
    const route = routes[key]
    if (!route) throw new Error(`unexpected request: ${key}`)
    return route(init)
  })
  vi.stubGlobal('fetch', fn)
  return {
    fn,
    calls: (key: string) => fn.mock.calls.filter(([input, init]) => `${init?.method ?? 'GET'} ${String(input)}` === key),
  }
}

export const authHeader = (init: RequestInit | undefined) => (init?.headers as Record<string, string> | undefined)?.Authorization
