import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { LoadPolicy } from 'hls.js'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setAccessToken } from '../api/client'
import { mockFetch, tokenResponse } from '../test/fetch'
import FakeHls from '../test/hls'
import { VideoPlayer } from './VideoPlayer'

vi.mock('hls.js/light', () => import('../test/hls'))

const C1 = 'c1000000-0000-0000-0000-000000000000'
const V1 = 'a1000000-0000-0000-0000-000000000001'
const THUMB = `GET /api/v1/media/${V1}/thumbnail`
const ready = { id: V1, type: 'video' as const, status: 'ready' as const }
// Opened like a real request, so setRequestHeader is allowed.
const openXhr = (headers: Record<string, string>) =>
  ({ readyState: 1, open: () => undefined, setRequestHeader: (k: string, v: string) => (headers[k] = v) }) as unknown as XMLHttpRequest
const jpeg = () => new Response('jpg', { status: 200, headers: { 'Content-Type': 'image/jpeg' } })

beforeEach(() => {
  FakeHls.reset()
  setAccessToken('t1')
  Object.defineProperty(URL, 'createObjectURL', { value: () => 'blob:poster', configurable: true })
  Object.defineProperty(URL, 'revokeObjectURL', { value: () => undefined, configurable: true })
})
afterEach(() => {
  setAccessToken(null)
  Reflect.deleteProperty(URL, 'createObjectURL')
  Reflect.deleteProperty(URL, 'revokeObjectURL')
})

async function player() {
  await waitFor(() => expect(FakeHls.instances.length).toBeGreaterThan(0))
  return FakeHls.instances[FakeHls.instances.length - 1]
}

describe('VideoPlayer', () => {
  it('plays the stream of the course with the thumbnail as poster', async () => {
    mockFetch({ [THUMB]: jpeg })
    render(<VideoPlayer courseId={C1} media={ready} label="Intro video" />)
    const hls = await player()
    const video = screen.getByLabelText('Intro video')

    expect(hls.source).toBe(`/api/v1/media/courses/${C1}/${V1}/stream/index.m3u8`)
    expect(hls.media).toBe(video)
    expect(hls.config.enableWorker).toBe(false)
    await waitFor(() => expect(video).toHaveAttribute('poster', 'blob:poster'))
  })

  it('sends the access token with playlist and segment requests', async () => {
    mockFetch({ [THUMB]: jpeg })
    render(<VideoPlayer courseId={C1} media={ready} label="Intro video" />)
    const hls = await player()
    const headers: Record<string, string> = {}
    await hls.config.xhrSetup?.(openXhr(headers), 'url', {} as never)
    expect(headers.Authorization).toBe('Bearer t1')
  })

  it('retries a request rejected with 401 once, after renewing the session', async () => {
    const f = mockFetch({ [THUMB]: jpeg, 'POST /api/v1/auth/refresh': () => tokenResponse('t2') })
    render(<VideoPlayer courseId={C1} media={ready} label="Intro video" />)
    const hls = await player()
    for (const key of ['manifestLoadPolicy', 'playlistLoadPolicy', 'fragLoadPolicy'] as const) {
      const retry = (hls.config[key] as LoadPolicy).default.errorRetry
      expect(retry?.maxNumRetry, key).toBe((FakeHls.DefaultConfig[key] as LoadPolicy).default.errorRetry?.maxNumRetry)
      const should = retry?.shouldRetry
      expect(should?.(retry!, 0, false, { code: 503, text: '', url: 'u' }, true), key).toBe(true)
      expect(should?.(retry!, 0, false, { code: 404, text: '', url: 'u' }, false), key).toBe(false)
    }
    const frag = (hls.config.fragLoadPolicy as LoadPolicy).default.errorRetry!
    await hls.config.xhrSetup?.(openXhr({}), 'url', {} as never) // the request that gets the 401
    expect(frag.shouldRetry?.(frag, 0, false, { code: 401, text: '', url: 'url' }, false)).toBe(true)
    const headers: Record<string, string> = {}
    await hls.config.xhrSetup?.(openXhr(headers), 'url', {} as never)
    expect(headers.Authorization).toBe('Bearer t2')
    expect(f.calls('POST /api/v1/auth/refresh')).toHaveLength(1)
  })

  it('shows a placeholder while the video is processing', () => {
    mockFetch({})
    render(<VideoPlayer courseId={C1} media={{ ...ready, status: 'processing' }} label="Intro video" />)
    expect(screen.getByRole('status')).toHaveTextContent('This video is still being processed.')
    expect(screen.queryByLabelText('Intro video')).not.toBeInTheDocument()
  })

  it('says when the video failed to process', () => {
    mockFetch({})
    render(<VideoPlayer courseId={C1} media={{ ...ready, status: 'failed' }} label="Intro video" />)
    expect(screen.getByText('This video is unavailable.')).toBeInTheDocument()
  })

  it('explains when the browser cannot play HLS with hls.js', async () => {
    FakeHls.supported = false
    mockFetch({ [THUMB]: jpeg })
    render(<VideoPlayer courseId={C1} media={ready} label="Intro video" />)
    expect(await screen.findByText(/This browser can't play the video/)).toBeInTheDocument()
    expect(FakeHls.instances).toHaveLength(0)
  })

  it('recovers from one media error, then gives up and offers to try again', async () => {
    mockFetch({ [THUMB]: jpeg })
    render(<VideoPlayer courseId={C1} media={ready} label="Intro video" />)
    const hls = await player()
    act(() => hls.emit('hlsError', { fatal: true, type: 'mediaError' }))
    expect(hls.recovered).toBe(1)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    act(() => hls.emit('hlsError', { fatal: false, type: 'networkError' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    act(() => hls.emit('hlsError', { fatal: true, type: 'networkError' }))
    expect(screen.getByRole('alert')).toHaveTextContent('The video could not be loaded.')
    expect(hls.destroyed).toBe(true)

    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(FakeHls.instances).toHaveLength(2))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    // The button is gone; keyboard users stay on the player.
    expect(screen.getByLabelText('Intro video')).toHaveFocus()
  })

  it('stops the player when it leaves the page', async () => {
    mockFetch({ [THUMB]: jpeg })
    const { unmount } = render(<VideoPlayer courseId={C1} media={ready} label="Intro video" />)
    const hls = await player()
    unmount()
    expect(hls.destroyed).toBe(true)
  })
})
