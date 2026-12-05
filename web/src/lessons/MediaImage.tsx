import { useMediaUrl } from './useMediaUrl'

/** An image from the Media Service, loaded with the access token (see useMediaUrl). */
export function MediaImage({ src, alt }: { src: string; alt: string }) {
  const { url, failed } = useMediaUrl(src)
  if (url) return <img src={url} alt={alt} />
  if (failed) {
    return <p className="media-image-fallback">{alt ? `Image: ${alt} (could not be loaded)` : 'This image could not be loaded.'}</p>
  }
  return (
    <div className="media-image-placeholder" role="status">
      Loading image…
    </div>
  )
}
