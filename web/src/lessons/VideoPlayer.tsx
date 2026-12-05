import type { LoadPolicy } from 'hls.js/light'
import { useEffect, useRef, useState } from 'react'
import type { LessonMedia } from '../api/courses'
import { streamSrc, thumbnailSrc } from './mediaPaths'
import { createStreamAuth, type StreamAuth } from './streamAuth'
import { useMediaUrl } from './useMediaUrl'

interface Props {
  courseId: string
  media: LessonMedia
  /** Names the player for screen readers, e.g. "Installing Go, video 1". */
  label: string
}

type PlayerState = 'loading' | 'playing' | 'unsupported' | 'failed'

/**
 * Plays a lesson video over HLS with hls.js (ADR-0003, ADR-0004), loaded only when a
 * lesson has a video. Every playlist and segment request needs the access token, which
 * the browser's own HLS player cannot send, so there is no native fallback: where
 * hls.js cannot run (no Media Source Extensions), the poster and a message show.
 */
export function VideoPlayer({ courseId, media, label }: Props) {
  if (media.status === 'processing') {
    return (
      <div className="video-placeholder" role="status">
        This video is still being processed. Check back in a few minutes.
      </div>
    )
  }
  if (media.status === 'failed') {
    return <div className="video-placeholder">This video is unavailable.</div>
  }
  return <ReadyVideo courseId={courseId} mediaId={media.id} label={label} />
}

function ReadyVideo({ courseId, mediaId, label }: { courseId: string; mediaId: string; label: string }) {
  const video = useRef<HTMLVideoElement>(null)
  const poster = useMediaUrl(thumbnailSrc(mediaId))
  const [state, setState] = useState<PlayerState>('loading')
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let destroyed = false
    let destroy: (() => void) | undefined
    void import('hls.js/light').then(
      ({ default: Hls }) => {
        if (destroyed || !video.current) return
        if (!Hls.isSupported()) {
          setState('unsupported')
          return
        }
        const auth = createStreamAuth()
        const defaults = Hls.DefaultConfig
        const hls = new Hls({
          // The worker would be created from a blob: URL, which the CSP does not allow.
          enableWorker: false,
          xhrSetup: (xhr, url) => auth.xhrSetup(xhr, url),
          manifestLoadPolicy: withAuthRetry(defaults.manifestLoadPolicy, auth),
          playlistLoadPolicy: withAuthRetry(defaults.playlistLoadPolicy, auth),
          fragLoadPolicy: withAuthRetry(defaults.fragLoadPolicy, auth),
        })
        let recoveredMedia = false
        hls.on(Hls.Events.MANIFEST_PARSED, () => setState('playing'))
        hls.on(Hls.Events.ERROR, (_event, data) => {
          if (!data.fatal) return
          // A decoding hiccup can often be recovered once; anything else ends playback.
          if (data.type === Hls.ErrorTypes.MEDIA_ERROR && !recoveredMedia) {
            recoveredMedia = true
            hls.recoverMediaError()
            return
          }
          hls.destroy()
          setState('failed')
        })
        hls.loadSource(streamSrc(courseId, mediaId))
        hls.attachMedia(video.current)
        destroy = () => hls.destroy()
      },
      () => {
        if (!destroyed) setState('failed')
      },
    )
    return () => {
      destroyed = true
      destroy?.()
    }
  }, [courseId, mediaId, attempt])

  return (
    <figure className="video">
      {state === 'unsupported' ? (
        <>
          {poster.url && <img src={poster.url} alt="" />}
          <figcaption className="media-image-fallback">This browser can't play the video. Try a current version of Chrome, Edge, Firefox or Safari.</figcaption>
        </>
      ) : (
        <>
          {/* Focusable like any <video controls>; explicit so focus can move here after Try again. */}
          <video ref={video} controls playsInline preload="metadata" poster={poster.url} aria-label={label} tabIndex={0} />
          {state === 'failed' && (
            <figcaption role="alert" className="form-error">
              The video could not be loaded.{' '}
              <button
                type="button"
                className="secondary inline"
                onClick={() => {
                  // The button goes away; keep keyboard users on the player.
                  video.current?.focus()
                  setState('loading')
                  setAttempt((n) => n + 1)
                }}
              >
                Try again
              </button>
            </figcaption>
          )}
        </>
      )}
    </figure>
  )
}

/** hls.js's retry policy, with a 401 handed to the stream auth (renew, retry once). */
function withAuthRetry(policy: LoadPolicy, auth: StreamAuth): LoadPolicy {
  const errorRetry = policy.default.errorRetry ?? { maxNumRetry: 0, retryDelayMs: 0, maxRetryDelayMs: 0 }
  return {
    default: {
      ...policy.default,
      errorRetry: {
        ...errorRetry,
        shouldRetry: (_config, retryCount, _timeout, response, retry) => auth.shouldRetry(retryCount, response, retry),
      },
    },
  }
}
