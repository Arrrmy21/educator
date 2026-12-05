import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, setAccessToken } from './client'
import { checkUpload, isAbort, MAX_UPLOAD_BYTES, uploadMedia } from './media'
import { mockFetch, tokenResponse, apiError } from '../test/fetch'
import { xhrAt, stubXhr } from '../test/xhr'

const item = { id: 'm1', type: 'image', status: 'ready', content_type: 'image/png', size_bytes: 3, created_at: '2026-12-05T10:00:00Z' }
const png = () => new File(['png'], 'photo.png', { type: 'image/png' })

beforeEach(() => {
  stubXhr()
  setAccessToken('t1')
})
afterEach(() => setAccessToken(null))

describe('uploadMedia', () => {
  it('sends the file with the token and reports progress', async () => {
    const progress: number[] = []
    const file = png()
    const done = uploadMedia(file, { onProgress: (f) => progress.push(f) })
    const xhr = await xhrAt()

    expect(xhr.method).toBe('POST')
    expect(xhr.url).toBe('/api/v1/media/upload')
    expect(xhr.headers.Authorization).toBe('Bearer t1')
    expect(xhr.body?.get('file')).toBe(file)
    xhr.progress(1, 4)
    xhr.progress(4, 4)
    xhr.respond(201, item)

    await expect(done).resolves.toEqual(item)
    expect(progress).toEqual([0, 0.25, 1])
  })

  it('renews an expiring token before sending, so a large file is not sent twice', async () => {
    const jwt = (exp: number) => `h.${btoa(JSON.stringify({ exp })).replace(/=+$/, '')}.s`
    setAccessToken(jwt(Math.floor(Date.now() / 1000) + 10))
    const f = mockFetch({ 'POST /api/v1/auth/refresh': () => tokenResponse('t2') })
    const done = uploadMedia(png())
    const xhr = await xhrAt(0)

    expect(f.calls('POST /api/v1/auth/refresh')).toHaveLength(1)
    expect(xhr.headers.Authorization).toBe('Bearer t2')
    xhr.respond(201, item)
    await expect(done).resolves.toEqual(item)
  })

  it('sends a token with time left as it is', async () => {
    const token = `h.${btoa(JSON.stringify({ exp: Math.floor(Date.now() / 1000) + 600 }))}.s`
    setAccessToken(token)
    mockFetch({})
    const done = uploadMedia(png())
    const xhr = await xhrAt(0)
    expect(xhr.headers.Authorization).toBe(`Bearer ${token}`)
    xhr.respond(201, item)
    await done
  })

  it('refreshes once on 401 and sends the file again', async () => {
    const f = mockFetch({ 'POST /api/v1/auth/refresh': () => tokenResponse('t2') })
    const done = uploadMedia(png())
    ;(await xhrAt(0)).respond(401, { error: { code: 'unauthenticated', message: 'x' } })
    const retry = await xhrAt(1)

    expect(retry.headers.Authorization).toBe('Bearer t2')
    retry.respond(201, item)
    await expect(done).resolves.toEqual(item)
    expect(f.calls('POST /api/v1/auth/refresh')).toHaveLength(1)
  })

  it('gives up when the session cannot be renewed', async () => {
    mockFetch({ 'POST /api/v1/auth/refresh': () => apiError(401, 'invalid_refresh_token') })
    const done = uploadMedia(png())
    ;(await xhrAt(0)).respond(401, { error: { code: 'unauthenticated', message: 'x' } })
    await expect(done).rejects.toMatchObject({ status: 401, code: 'unauthenticated' })
  })

  it('cancels the request when the signal aborts', async () => {
    const controller = new AbortController()
    const done = uploadMedia(png(), { signal: controller.signal })
    const xhr = await xhrAt()
    controller.abort()

    const err: unknown = await done.catch((e: unknown) => e)
    expect(isAbort(err)).toBe(true)
    expect(xhr.aborted).toBe(true)
  })

  it('rejects with the API error and its fields', async () => {
    const done = uploadMedia(png())
    ;(await xhrAt()).respond(400, {
      error: { code: 'validation_failed', message: 'x', fields: { file: 'must be an MP4 video or a JPEG or PNG image' } },
    })
    const err = await done.catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).fields.file).toBe('must be an MP4 video or a JPEG or PNG image')
  })

  it('rejects with a TypeError when the network fails', async () => {
    const done = uploadMedia(png())
    ;(await xhrAt()).fail()
    await expect(done).rejects.toBeInstanceOf(TypeError)
  })
})

describe('checkUpload', () => {
  const big = (name: string, type: string, size: number) => {
    const f = new File([], name, { type })
    vi.spyOn(f, 'size', 'get').mockReturnValue(size)
    return f
  }

  it.each([
    ['clip.mp4', 'video/mp4', 10, undefined],
    ['photo.JPG', '', 10, undefined],
    ['photo.png', 'image/png', MAX_UPLOAD_BYTES, undefined],
    ['notes.txt', 'text/plain', 10, 'must be an MP4 video or a JPEG or PNG image'],
    ['anim.gif', 'image/gif', 10, 'must be an MP4 video or a JPEG or PNG image'],
    ['clip.mp4', 'video/mp4', MAX_UPLOAD_BYTES + 1, 'must be at most 2 GB'],
    ['clip.mp4', 'video/mp4', 0, 'is empty'],
  ])('%s (%s, %i bytes)', (name, type, size, want) => {
    expect(checkUpload(big(name, type, size))).toBe(want)
  })
})
