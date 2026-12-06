// Video playback the way hls.js does it: load the playlist, buffer ahead, then keep
// the buffer full while the playhead advances in real time (scaled by SPEED).

import { sleep } from 'k6'
import { Counter, Trend } from 'k6/metrics'
import { BUFFER_SECONDS, SPEED } from './config.js'

export const videoStartupTime = new Trend('video_startup_time', true)
export const videoStalls = new Counter('video_stalls')
// Videos not watched to the end: a failed request or an unusable playlist.
export const videoFailures = new Counter('video_failures')

// parsePlaylist returns the segments of a VOD media playlist: each #EXTINF duration
// with the URI on the next non-tag line.
export function parsePlaylist(text) {
  const segments = []
  let duration = null
  for (const raw of text.split('\n')) {
    const line = raw.trim()
    if (line.startsWith('#EXTINF:')) {
      duration = parseFloat(line.slice('#EXTINF:'.length))
    } else if (line !== '' && !line.startsWith('#') && duration !== null) {
      segments.push({ uri: line, duration })
      duration = null
    }
  }
  return segments
}

// playVideo watches a video to the end and returns whether it could; a failure is
// counted in video_failures.
export function playVideo(client, courseId, mediaId) {
  const ok = watch(client, courseId, mediaId)
  if (!ok) videoFailures.add(1)
  return ok
}

function watch(client, courseId, mediaId) {
  const base = `/media/courses/${courseId}/${mediaId}/stream/`
  // A token renewal (a login) is not part of the video's startup time.
  client.auth()
  const requested = Date.now()
  const res = client.get(base + 'index.m3u8', 'GET /media/courses/{id}/{id}/stream/index.m3u8', { kind: 'playlist' })
  if (res.status !== 200) return false
  const segments = parsePlaylist(res.body)
  if (segments.length === 0) return false

  let buffered = 0 // media seconds downloaded
  let playhead = 0 // media seconds played
  let clock = null // wall time the playhead was last moved; null until playback starts

  // advance moves the playhead by the wall time since the last call. Reaching the end
  // of the buffer before the last segment is in is a stall: the player would freeze.
  const advance = (moreToLoad) => {
    const now = Date.now()
    if (clock !== null) {
      const next = playhead + ((now - clock) / 1000) * SPEED
      if (next > buffered && moreToLoad) videoStalls.add(1)
      playhead = Math.min(next, buffered)
    }
    clock = now
  }

  for (let i = 0; i < segments.length; i++) {
    // The web player renews its token ahead of time (streamAuth.ts), so playback does not
    // wait for it: hold the playhead while this one logs in again.
    const renewStart = Date.now()
    client.auth()
    if (clock !== null) {
      clock += Date.now() - renewStart
      advance(true)
      const ahead = buffered - playhead
      if (ahead > BUFFER_SECONDS) {
        sleep((ahead - BUFFER_SECONDS) / SPEED)
        advance(true)
      }
    }
    const seg = client.get(base + segments[i].uri, 'GET /media/courses/{id}/{id}/stream/{segment}', {
      kind: 'segment',
      discardBody: true,
    })
    if (seg.status !== 200) return false
    if (i === 0) {
      videoStartupTime.add(Date.now() - requested)
      clock = Date.now()
    } else {
      advance(true)
    }
    buffered += segments[i].duration
  }

  advance(false)
  sleep((buffered - playhead) / SPEED)
  return true
}
