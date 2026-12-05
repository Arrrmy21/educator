import { useEffect, useState } from 'react'
import { API_BASE, apiBlob } from '../api/client'

interface Loaded {
  src: string
  url?: string
  failed?: boolean
}

/**
 * An image from the Media Service. <img> cannot send the access token, which lives
 * only in page memory, so the image is fetched through the API client (with its
 * refresh on 401) and shown from a blob URL, revoked when the image leaves the page.
 */
export function MediaImage({ src, alt }: { src: string; alt: string }) {
  const [loaded, setLoaded] = useState<Loaded | null>(null)

  useEffect(() => {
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
  const current = loaded?.src === src ? loaded : null
  if (current?.url) return <img src={current.url} alt={alt} />
  if (current?.failed) {
    return <p className="media-image-fallback">{alt ? `Image: ${alt} (could not be loaded)` : 'This image could not be loaded.'}</p>
  }
  return (
    <div className="media-image-placeholder" role="status">
      Loading image…
    </div>
  )
}
