import { currentAccessToken, ensureFreshToken, renewAfter401 } from '../api/client'

/**
 * The access token for one HLS player's playlist and segment requests, which hls.js
 * sends itself (ADR-0004: `xhrSetup`). A token about to expire is renewed before a
 * request; a 401 renews the session and retries that request once.
 */
export interface StreamAuth {
  /** For hls.js `xhrSetup`, which gets the request before it is opened. */
  xhrSetup(xhr: XMLHttpRequest, url: string): Promise<void>
  /** For hls.js `errorRetry.shouldRetry`: `retry` is hls.js's own decision. */
  shouldRetry(retryCount: number, response: { code?: number; url?: string } | undefined, retry: boolean): boolean
}

export function createStreamAuth(): StreamAuth {
  let renewal: Promise<boolean> | null = null
  // The token each URL was last sent with: a 401 is judged by the token that request
  // carried, not by one a later request already got.
  const sentWith = new Map<string, string | null>()
  return {
    async xhrSetup(xhr, url) {
      // A retry after a 401 waits for the new token.
      if (renewal) await renewal
      await ensureFreshToken()
      // Headers can be set only on an opened request; hls.js opens it itself when
      // xhrSetup leaves it closed, but by then the header would be missing.
      if (xhr.readyState === XMLHttpRequest.UNSENT) xhr.open('GET', url, true)
      const token = currentAccessToken()
      sentWith.set(url, token)
      if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`)
    },
    shouldRetry(retryCount, response, retry) {
      if (response?.code !== 401) return retry
      // A token fresh from refresh was rejected too: stop instead of looping.
      if (retryCount > 0) return false
      renewal ??= renewAfter401(sentWith.get(response.url ?? '') ?? null)
        .catch(() => false)
        .finally(() => {
          renewal = null
        })
      return true
    },
  }
}
