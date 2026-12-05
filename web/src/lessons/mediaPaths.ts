import { API_BASE } from '../api/client'

const enc = encodeURIComponent

/** The thumbnail of a media item: the image itself, or a frame of a video. */
export function thumbnailSrc(mediaId: string): string {
  return `${API_BASE}/media/${enc(mediaId)}/thumbnail`
}

/** The HLS playlist of a video, through the course that shows it (the gateway checks both). */
export function streamSrc(courseId: string, mediaId: string): string {
  return `${API_BASE}/media/courses/${enc(courseId)}/${enc(mediaId)}/stream/index.m3u8`
}
