import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSessionExpired, setAccessToken } from '../api/client'
import { apiError, mockFetch, tokenResponse } from '../test/fetch'
import { createStreamAuth } from './streamAuth'

const REFRESH = 'POST /api/v1/auth/refresh'
const jwt = (secondsLeft: number) => `h.${btoa(JSON.stringify({ exp: Math.floor(Date.now() / 1000) + secondsLeft }))}.s`

const URL1 = '/api/v1/media/courses/c/m/stream/index.m3u8'
const URL2 = '/api/v1/media/courses/c/m/stream/seg_00000.ts'

/** Like a real XMLHttpRequest, headers can be set only once it is opened. hls.js hands xhrSetup an unopened one. */
function fakeXhr() {
  const headers: Record<string, string> = {}
  const state = { opened: '' }
  const xhr = {
    get readyState() {
      return state.opened ? 1 : 0
    },
    open: (method: string, url: string) => (state.opened = `${method} ${url}`),
    setRequestHeader: (k: string, v: string) => {
      if (!state.opened) throw new DOMException('not opened', 'InvalidStateError')
      headers[k] = v
    },
  } as unknown as XMLHttpRequest
  return { headers, state, xhr }
}

const r401 = (url: string) => ({ code: 401, url })

beforeEach(() => setAccessToken(null))
afterEach(() => setAccessToken(null))

describe('stream auth', () => {
  it('opens the request and adds the access token', async () => {
    const token = jwt(600)
    setAccessToken(token)
    mockFetch({})
    const { headers, state, xhr } = fakeXhr()
    await createStreamAuth().xhrSetup(xhr, URL1)
    expect(state.opened).toBe(`GET ${URL1}`)
    expect(headers.Authorization).toBe(`Bearer ${token}`)
  })

  it('judges a 401 by the token that request sent, not by a later one', async () => {
    setAccessToken('t1')
    const f = mockFetch({ [REFRESH]: () => tokenResponse('t3') })
    const auth = createStreamAuth()
    await auth.xhrSetup(fakeXhr().xhr, URL1) // sent with t1
    setAccessToken('t2') // renewed meanwhile by another request
    await auth.xhrSetup(fakeXhr().xhr, URL2) // sent with t2

    expect(auth.shouldRetry(0, r401(URL1), false)).toBe(true)
    const retry = fakeXhr()
    await auth.xhrSetup(retry.xhr, URL1)
    // t2 is newer than what URL1 was sent with: retry with it, no refresh needed.
    expect(retry.headers.Authorization).toBe('Bearer t2')
    expect(f.calls(REFRESH)).toHaveLength(0)
  })

  it('renews a token about to expire before the request', async () => {
    setAccessToken(jwt(5))
    const f = mockFetch({ [REFRESH]: () => tokenResponse('t2') })
    const { headers, xhr } = fakeXhr()
    await createStreamAuth().xhrSetup(xhr, URL1)
    expect(headers.Authorization).toBe('Bearer t2')
    expect(f.calls(REFRESH)).toHaveLength(1)
  })

  it('on 401 renews the session once and retries with the new token', async () => {
    setAccessToken('t1')
    const f = mockFetch({ [REFRESH]: () => tokenResponse('t2') })
    const auth = createStreamAuth()
    await auth.xhrSetup(fakeXhr().xhr, URL1)

    expect(auth.shouldRetry(0, r401(URL1), false)).toBe(true)
    const retry = fakeXhr()
    await auth.xhrSetup(retry.xhr, URL1)
    expect(retry.headers.Authorization).toBe('Bearer t2')
    expect(f.calls(REFRESH)).toHaveLength(1)

    // The new token was rejected as well.
    expect(auth.shouldRetry(1, r401(URL1), false)).toBe(false)
  })

  it('renews once for several requests rejected together', async () => {
    setAccessToken('t1')
    const f = mockFetch({ [REFRESH]: () => tokenResponse('t2') })
    const auth = createStreamAuth()
    await auth.xhrSetup(fakeXhr().xhr, URL1)
    expect(auth.shouldRetry(0, r401(URL1), false)).toBe(true)
    expect(auth.shouldRetry(0, r401(URL1), false)).toBe(true)
    await auth.xhrSetup(fakeXhr().xhr, URL1)
    expect(f.calls(REFRESH)).toHaveLength(1)
  })

  it('ends the session when it cannot be renewed', async () => {
    setAccessToken('t1')
    mockFetch({ [REFRESH]: () => apiError(401, 'invalid_refresh_token') })
    const expired = vi.fn()
    const unsubscribe = onSessionExpired(expired)
    const auth = createStreamAuth()
    await auth.xhrSetup(fakeXhr().xhr, URL1)
    auth.shouldRetry(0, r401(URL1), false)
    const retry = fakeXhr()
    await auth.xhrSetup(retry.xhr, URL1)

    expect(expired).toHaveBeenCalledOnce()
    expect(retry.headers.Authorization).toBeUndefined()
    unsubscribe()
  })

  it("leaves other errors to hls.js's own retry rules", () => {
    const auth = createStreamAuth()
    expect(auth.shouldRetry(0, { code: 503, url: URL1 }, true)).toBe(true)
    expect(auth.shouldRetry(0, { code: 404, url: URL1 }, false)).toBe(false)
    expect(auth.shouldRetry(0, undefined, true)).toBe(true)
  })
})
