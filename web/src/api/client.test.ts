import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiError, authHeader, json, mockFetch, tokenResponse } from '../test/fetch'
import { ApiError, apiRequest, logoutSession, onSessionExpired, refreshSession, setAccessToken } from './client'

afterEach(() => setAccessToken(null))

const ME = 'GET /api/v1/users/me'
const REFRESH = 'POST /api/v1/auth/refresh'

describe('apiRequest', () => {
  it('sends the access token on authenticated requests only', async () => {
    setAccessToken('t1')
    const f = mockFetch({ [ME]: () => json(200, {}), 'POST /api/v1/auth/login': () => json(200, {}) })

    await apiRequest('/users/me', { auth: true })
    await apiRequest('/auth/login', { method: 'POST', body: {} })

    expect(authHeader(f.calls(ME)[0][1])).toBe('Bearer t1')
    expect(authHeader(f.calls('POST /api/v1/auth/login')[0][1])).toBeUndefined()
  })

  it('refreshes once on 401 and retries with the new token', async () => {
    setAccessToken('old')
    const f = mockFetch({
      [ME]: (init) => (authHeader(init) === 'Bearer new' ? json(200, { id: 'u1' }) : apiError(401, 'unauthenticated')),
      [REFRESH]: () => tokenResponse('new'),
    })

    await expect(apiRequest('/users/me', { auth: true })).resolves.toEqual({ id: 'u1' })
    expect(f.calls(REFRESH)).toHaveLength(1)
    expect(f.calls(ME)).toHaveLength(2)
  })

  it('shares one refresh between concurrent 401s', async () => {
    setAccessToken('old')
    let releaseRefresh!: () => void
    const refreshGate = new Promise<void>((resolve) => (releaseRefresh = resolve))
    const f = mockFetch({
      [ME]: (init) => (authHeader(init) === 'Bearer new' ? json(200, {}) : apiError(401, 'unauthenticated')),
      [REFRESH]: async () => {
        await refreshGate
        return tokenResponse('new')
      },
    })

    const both = Promise.all([apiRequest('/users/me', { auth: true }), apiRequest('/users/me', { auth: true })])
    await vi.waitFor(() => expect(f.calls(REFRESH)).toHaveLength(1))
    releaseRefresh()
    await both

    expect(f.calls(REFRESH)).toHaveLength(1)
  })

  it('does not refresh again when another request already renewed the token', async () => {
    setAccessToken('old')
    const f = mockFetch({
      [ME]: (init) => {
        if (authHeader(init) === 'Bearer new') return json(200, {})
        setAccessToken('new') // simulates a refresh that finished while this request was in flight
        return apiError(401, 'unauthenticated')
      },
      [REFRESH]: () => tokenResponse('newer'),
    })

    await apiRequest('/users/me', { auth: true })
    expect(f.calls(REFRESH)).toHaveLength(0)
  })

  it('reports an expired session when the refresh is rejected', async () => {
    setAccessToken('old')
    const expired = vi.fn()
    const unsubscribe = onSessionExpired(expired)
    mockFetch({ [ME]: () => apiError(401, 'unauthenticated'), [REFRESH]: () => apiError(401, 'invalid_refresh_token') })

    await expect(apiRequest('/users/me', { auth: true })).rejects.toMatchObject({ status: 401 })
    expect(expired).toHaveBeenCalledOnce()
    unsubscribe()
  })

  it('gives up when even a fresh token is rejected', async () => {
    setAccessToken('old')
    const expired = vi.fn()
    const unsubscribe = onSessionExpired(expired)
    const f = mockFetch({ [ME]: () => apiError(401, 'unauthenticated'), [REFRESH]: () => tokenResponse('new') })

    await expect(apiRequest('/users/me', { auth: true })).rejects.toMatchObject({ status: 401 })
    expect(f.calls(REFRESH)).toHaveLength(1)
    expect(expired).toHaveBeenCalledOnce()
    unsubscribe()
  })

  it('does not refresh on 401 from unauthenticated requests', async () => {
    const f = mockFetch({ 'POST /api/v1/auth/login': () => apiError(401, 'invalid_credentials') })

    await expect(apiRequest('/auth/login', { method: 'POST', body: {} })).rejects.toMatchObject({ code: 'invalid_credentials' })
    expect(f.calls(REFRESH)).toHaveLength(0)
  })

  it('parses the error envelope, including validation fields', async () => {
    mockFetch({ 'POST /api/v1/auth/register': () => apiError(400, 'validation_failed', { email: 'is required' }) })

    const err = await apiRequest('/auth/register', { method: 'POST', body: {} }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 400, code: 'validation_failed', fields: { email: 'is required' } })
  })

  it('handles non-JSON error pages from the gateway', async () => {
    mockFetch({ 'POST /api/v1/auth/login': () => new Response('<html>429</html>', { status: 429 }) })

    await expect(apiRequest('/auth/login', { method: 'POST', body: {} })).rejects.toMatchObject({ status: 429, code: 'http_429' })
  })

  it('returns undefined for 204 responses', async () => {
    mockFetch({ 'POST /api/v1/auth/logout': () => new Response(null, { status: 204 }) })

    await expect(apiRequest('/auth/logout', { method: 'POST' })).resolves.toBeUndefined()
  })
})

describe('refreshSession', () => {
  it('resolves false without a valid refresh cookie', async () => {
    mockFetch({ [REFRESH]: () => apiError(401, 'invalid_refresh_token') })
    await expect(refreshSession()).resolves.toBe(false)
  })

  it('throws for failures other than 401', async () => {
    mockFetch({ [REFRESH]: () => apiError(503, 'unavailable') })
    await expect(refreshSession()).rejects.toMatchObject({ status: 503 })
  })

  it('holds a Web Lock while refreshing so tabs take turns', async () => {
    const request = vi.fn((_name: string, fn: () => Promise<unknown>) => fn())
    vi.stubGlobal('navigator', { locks: { request } })
    mockFetch({ [REFRESH]: () => tokenResponse('new') })

    await expect(refreshSession()).resolves.toBe(true)
    expect(request).toHaveBeenCalledWith('educator-auth-refresh', expect.any(Function))
  })
})

const gate = () => {
  let release!: () => void
  const opened = new Promise<void>((resolve) => (release = resolve))
  return { opened, release }
}

describe('session races', () => {
  it('ignores a refresh that was started before a login and fails after it', async () => {
    const refresh = gate()
    const f = mockFetch({
      [REFRESH]: async () => {
        await refresh.opened
        return apiError(401, 'invalid_refresh_token')
      },
      [ME]: () => json(200, {}),
    })

    const startup = refreshSession()
    setAccessToken('from-login')
    refresh.release()
    await expect(startup).resolves.toBe(true)

    await apiRequest('/users/me', { auth: true })
    expect(authHeader(f.calls(ME)[0][1])).toBe('Bearer from-login')
  })

  it('waits for an in-flight refresh before logging out, then drops the token', async () => {
    const refresh = gate()
    const f = mockFetch({
      [REFRESH]: async () => {
        await refresh.opened
        return tokenResponse('rotated')
      },
      'POST /api/v1/auth/logout': () => new Response(null, { status: 204 }),
      [ME]: () => apiError(401, 'unauthenticated'),
    })

    const inFlight = refreshSession()
    const logout = logoutSession()
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(f.calls('POST /api/v1/auth/logout')).toHaveLength(0)

    refresh.release()
    await inFlight
    await logout
    expect(f.calls('POST /api/v1/auth/logout')).toHaveLength(1)

    await apiRequest('/users/me', { auth: true }).catch(() => undefined)
    expect(authHeader(f.calls(ME)[0][1])).toBeUndefined()
  })

  it('keeps the session when the server does not confirm the logout', async () => {
    setAccessToken('t1')
    const f = mockFetch({
      'POST /api/v1/auth/logout': () => new Response('<html>429</html>', { status: 429 }),
      [ME]: () => json(200, {}),
    })

    await expect(logoutSession()).rejects.toMatchObject({ status: 429 })
    await apiRequest('/users/me', { auth: true })
    expect(authHeader(f.calls(ME)[0][1])).toBe('Bearer t1')
  })

  it('gives the refresh request a timeout so a hung one cannot hold the lock forever', async () => {
    const f = mockFetch({ [REFRESH]: () => tokenResponse('new') })
    await refreshSession()
    expect(f.calls(REFRESH)[0][1]?.signal).toBeInstanceOf(AbortSignal)
  })
})
