import { thumbnailSrc } from './mediaPaths'
import { useMediaUrl } from './useMediaUrl'

/** A small decorative thumbnail; shows nothing until loaded, or if it fails. */
export function MediaThumbnail({ mediaId }: { mediaId: string }) {
  const { url } = useMediaUrl(thumbnailSrc(mediaId))
  return url ? <img className="thumb" src={url} alt="" /> : <span className="thumb" aria-hidden="true" />
}
