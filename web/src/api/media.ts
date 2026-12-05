import { API_BASE, ensureFreshToken, parseApiError, withAuthRetry } from './client'

// Uploads to the Media Service (ADR-0006). fetch reports no upload progress, so this
// uses XMLHttpRequest; the token and the one refresh on 401 come from client.ts. The
// gateway checks the token only when the request starts, so a long upload may outlive it.

export type MediaType = 'video' | 'image'

export interface MediaItem {
  id: string
  type: MediaType
  status: 'processing' | 'ready' | 'failed'
  content_type: string
  size_bytes: number
  created_at: string
}

/** The largest file Media accepts (2 GiB). */
export const MAX_UPLOAD_BYTES = 2 * 1024 ** 3

const ACCEPTED: Record<string, MediaType> = {
  'video/mp4': 'video',
  'image/jpeg': 'image',
  'image/png': 'image',
}
const EXTENSIONS: Record<string, string> = { mp4: 'video/mp4', jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png' }

/** The `accept` attribute for a file input. */
export const UPLOAD_ACCEPT = Object.keys(ACCEPTED).join(',')

/**
 * Why a file cannot be uploaded, or undefined if it may be. A quick check only: Media
 * decides the type from the file's bytes, not from its name or the browser's guess.
 */
export function checkUpload(file: File): string | undefined {
  const type = file.type || EXTENSIONS[file.name.split('.').pop()?.toLowerCase() ?? ''] || ''
  if (!(type in ACCEPTED)) return 'must be an MP4 video or a JPEG or PNG image'
  if (file.size === 0) return 'is empty'
  if (file.size > MAX_UPLOAD_BYTES) return 'must be at most 2 GB'
  return undefined
}

export interface UploadOptions {
  /** Called with the fraction of the file sent, from 0 to 1. */
  onProgress?(fraction: number): void
  /** Aborting cancels the upload; the promise then rejects with an AbortError. */
  signal?: AbortSignal
}

interface XhrResult {
  status: number
  statusText: string
  text: string
}

export async function uploadMedia(file: File, { onProgress, signal }: UploadOptions = {}): Promise<MediaItem> {
  await ensureFreshToken()
  const res = await withAuthRetry((token) => send(file, token, onProgress, signal))
  if (res.status !== 201) throw parseApiError(res.status, res.statusText, res.text)
  return JSON.parse(res.text) as MediaItem
}

function send(file: File, token: string | null, onProgress?: (fraction: number) => void, signal?: AbortSignal): Promise<XhrResult> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(abortError())
      return
    }
    const xhr = new XMLHttpRequest()
    const onAbort = () => xhr.abort()
    const done = () => signal?.removeEventListener('abort', onAbort)
    xhr.open('POST', `${API_BASE}/media/upload`)
    if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress?.(e.loaded / e.total)
    }
    xhr.onload = () => {
      done()
      resolve({ status: xhr.status, statusText: xhr.statusText, text: xhr.responseText })
    }
    xhr.onerror = () => {
      done()
      // Like fetch: no response at all is a TypeError, which describeError explains.
      reject(new TypeError('upload failed'))
    }
    xhr.onabort = () => {
      done()
      reject(abortError())
    }
    signal?.addEventListener('abort', onAbort)
    const body = new FormData()
    body.append('file', file)
    onProgress?.(0)
    xhr.send(body)
  })
}

function abortError() {
  return new DOMException('The upload was cancelled.', 'AbortError')
}

export function isAbort(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}
