// A stand-in for hls.js in jsdom, which has no Media Source Extensions. Use with
// vi.mock('hls.js/light', () => import('../test/hls')).
import type { HlsConfig, LoadPolicy } from 'hls.js'

type Handler = (event: string, data: unknown) => void

const policy = (maxNumRetry: number): LoadPolicy =>
  ({ default: { maxTimeToFirstByteMs: 1000, errorRetry: { maxNumRetry, retryDelayMs: 0, maxRetryDelayMs: 0 } } }) as unknown as LoadPolicy

export default class FakeHls {
  static supported = true
  static instances: FakeHls[] = []
  static isSupported = () => FakeHls.supported
  static DefaultConfig = { manifestLoadPolicy: policy(1), playlistLoadPolicy: policy(2), fragLoadPolicy: policy(6) }
  static Events = { MANIFEST_PARSED: 'hlsManifestParsed', ERROR: 'hlsError' }
  static ErrorTypes = { MEDIA_ERROR: 'mediaError', NETWORK_ERROR: 'networkError' }

  static reset() {
    FakeHls.supported = true
    FakeHls.instances = []
  }

  config: Partial<HlsConfig>
  handlers: Record<string, Handler> = {}
  source = ''
  media: HTMLMediaElement | null = null
  destroyed = false
  recovered = 0

  constructor(config: Partial<HlsConfig>) {
    this.config = config
    FakeHls.instances.push(this)
  }
  on(event: string, handler: Handler) {
    this.handlers[event] = handler
  }
  loadSource(src: string) {
    this.source = src
  }
  attachMedia(media: HTMLMediaElement) {
    this.media = media
  }
  destroy() {
    this.destroyed = true
  }
  recoverMediaError() {
    this.recovered++
  }
  emit(event: string, data: unknown = {}) {
    this.handlers[event]?.(event, data)
  }
}
