import { useEffect, useState } from 'react'
import { API_BASE, apiBlob } from '../api/client'

interface Loaded {
  src: string
  url?: string
  failed?: boolean
}

export interface MediaUrl {
  /** A blob URL for the file, once loaded. */
  url?: string
  failed: boolean
}

/**
 * A Media Service file (`/api/v1/media/...`) as a blob URL. <img> and <video poster>
 * cannot send the access token, which lives only in page memory, so the file is fetched
 * through the API client (with its refresh on 401); the URL is revoked when the
 * component unmounts or src changes. A null src loads nothing.
 */
export function useMediaUrl(src: string | null): MediaUrl {
  const [loaded, setLoaded] = useState<Loaded | null>(null)

  useEffect(() => {
    if (src === null) return
    const controller = new AbortController()
    let url: string | null = null
    apiBlob(src.slice(API_BASE.length), controller.signal).then(
      (blob) => {
        // Cleanup has run already: a URL made now would never be revoked.
        if (controller.signal.aborted) return
        url = URL.createObjectURL(blob)
        setLoaded({ src, url })
      },
      () => {
        if (!controller.signal.aborted) setLoaded({ src, failed: true })
      },
    )
    return () => {
      controller.abort()
      if (url) {
        URL.revokeObjectURL(url)
        // Forget it too: if src changes back, this result would match again.
        const revoked = url
        setLoaded((l) => (l?.url === revoked ? null : l))
      }
    }
  }, [src])

  // A result for an earlier src is stale while the new one loads.
  const current = loaded !== null && loaded.src === src ? loaded : null
  return { url: current?.url, failed: current?.failed ?? false }
}
