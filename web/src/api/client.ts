// Fetch wrapper for the gateway's /api/v1 routes. It keeps the access token in memory
// only (never in storage, see ADR-0004) and renews it through the refresh cookie on 401.

export const API_BASE = '/api/v1'

const REFRESH_LOCK = 'educator-auth-refresh'
// Every tab waits for the lock while a refresh runs, so a hung one must not hold it for long.
const REFRESH_TIMEOUT_MS = 10_000

export interface TokenResponse {
  access_token: string
  token_type: string
  expires_in: number
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: Record<string, string>

  constructor(status: number, code: string, message: string, fields: Record<string, string> = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

let accessToken: string | null = null
// Bumped by every login or logout, so a refresh that was already in flight cannot
// overwrite the session that replaced it.
let generation = 0
let refreshing: Promise<boolean> | null = null
const expiredListeners = new Set<() => void>()

export function setAccessToken(token: string | null): void {
  accessToken = token
  generation++
}

/** Registers a callback for when the session cannot be renewed; returns an unsubscribe function. */
export function onSessionExpired(listener: () => void): () => void {
  expiredListeners.add(listener)
  return () => {
    expiredListeners.delete(listener)
  }
}

function sessionExpired(): void {
  accessToken = null
  for (const listener of expiredListeners) listener()
}

/**
 * Exchanges the refresh cookie for a new access token. Resolves false when there is no
 * valid session (401); throws ApiError for other failures, such as 503 or 429.
 *
 * Each refresh rotates the cookie, so two refreshes sent with the same cookie would make
 * one of them fail with 401. Callers in this tab therefore share one request, and a Web
 * Lock makes tabs take turns: a tab waiting for the lock sends the cookie the previous
 * refresh has just set.
 */
export function refreshSession(): Promise<boolean> {
  refreshing ??= withRefreshLock(sendRefresh).finally(() => {
    refreshing = null
  })
  return refreshing
}

function withRefreshLock<T>(fn: () => Promise<T>): Promise<T> {
  // Web Locks are missing in old browsers and in jsdom; without them only the in-tab sharing applies.
  if (typeof navigator !== 'undefined' && navigator.locks) {
    return navigator.locks.request(REFRESH_LOCK, fn)
  }
  return fn()
}

async function sendRefresh(): Promise<boolean> {
  const startedIn = generation
  const res = await fetch(`${API_BASE}/auth/refresh`, {
    method: 'POST',
    signal: AbortSignal.timeout(REFRESH_TIMEOUT_MS),
  })
  if (startedIn !== generation) return accessToken !== null
  if (res.status === 401) {
    accessToken = null
    return false
  }
  if (!res.ok) throw await toApiError(res)
  const body = (await res.json()) as TokenResponse
  accessToken = body.access_token
  return true
}

/**
 * Revokes the refresh cookie on the server, then drops the access token.
 *
 * It runs after any refresh in flight and under the same lock: otherwise a refresh
 * could rotate the cookie past the logout, and the new cookie would restore the session
 * on the next page load. Throws when the server did not confirm, because the cookie may
 * then still be valid; the caller must not show the user as logged out.
 */
export async function logoutSession(): Promise<void> {
  await refreshing?.catch(() => undefined)
  // Not an auth request: a refresh inside the lock would wait for this lock forever.
  await withRefreshLock(() => apiRequest<void>('/auth/logout', { method: 'POST' }))
  setAccessToken(null)
}

interface RequestOptions {
  method?: string
  body?: unknown
  /** Send the access token, and on 401 refresh once and retry. */
  auth?: boolean
  signal?: AbortSignal
}

export async function apiRequest<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const res = await send(path, options)
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

/** Fetches a binary resource, such as a media image, with the access token. */
export async function apiBlob(path: string, signal?: AbortSignal): Promise<Blob> {
  const res = await send(path, { auth: true, signal })
  return res.blob()
}

/** Sends the request and returns the successful response; throws ApiError otherwise. */
async function send(path: string, { method = 'GET', body, auth = false, signal }: RequestOptions): Promise<Response> {
  const attempt = (token: string | null) => {
    const headers: Record<string, string> = {}
    if (body !== undefined) headers['Content-Type'] = 'application/json'
    if (auth && token) headers.Authorization = `Bearer ${token}`
    return fetch(API_BASE + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    })
  }

  const sentWith = accessToken
  let res = await attempt(sentWith)
  if (auth && res.status === 401) {
    // Another request may have renewed the token while this one was in flight.
    const renewed = accessToken !== null && accessToken !== sentWith ? true : await refreshSession()
    if (!renewed) {
      sessionExpired()
      throw await toApiError(res)
    }
    res = await attempt(accessToken)
    if (res.status === 401) {
      // A token fresh from refresh was rejected; stop instead of refreshing in a loop.
      sessionExpired()
    }
  }
  if (!res.ok) throw await toApiError(res)
  return res
}

interface ErrorBody {
  error?: { code?: string; message?: string; fields?: Record<string, string> }
}

async function toApiError(res: Response): Promise<ApiError> {
  try {
    const body = (await res.json()) as ErrorBody
    if (body.error?.code) {
      return new ApiError(res.status, body.error.code, body.error.message ?? res.statusText, body.error.fields)
    }
  } catch {
    // Not JSON: e.g. nginx's own 429 or 502 pages.
  }
  return new ApiError(res.status, `http_${res.status}`, res.statusText || `HTTP ${res.status}`)
}
