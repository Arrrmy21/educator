import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setAccessToken } from '../api/client'
import { apiError, authHeader, mockFetch, tokenResponse } from '../test/fetch'
import { LessonContent } from './LessonContent'

const IMG = '/api/v1/media/0193abcd-1234-7abc-9def-0123456789ab/thumbnail'
const OTHER = '/api/v1/media/0193abcd-1234-7abc-9def-ffffffffffff/thumbnail'
const REFRESH = 'POST /api/v1/auth/refresh'

const png = () => new Response('png', { status: 200, headers: { 'Content-Type': 'image/png' } })

// jsdom has no blob URLs; each created URL is numbered so tests can tell them apart.
let created: string[]
const createObjectURL = vi.fn<(blob: Blob) => string>(() => {
  created.push(`blob:test/${created.length + 1}`)
  return created[created.length - 1]
})
const revokeObjectURL = vi.fn<(url: string) => void>()

beforeEach(() => {
  created = []
  createObjectURL.mockClear()
  revokeObjectURL.mockClear()
  Object.defineProperty(URL, 'createObjectURL', { value: createObjectURL, configurable: true })
  Object.defineProperty(URL, 'revokeObjectURL', { value: revokeObjectURL, configurable: true })
  setAccessToken('t1')
})

afterEach(() => {
  setAccessToken(null)
  Reflect.deleteProperty(URL, 'createObjectURL')
  Reflect.deleteProperty(URL, 'revokeObjectURL')
})

describe('media images in lessons', () => {
  it('loads the image with the access token and shows it from a blob URL', async () => {
    const f = mockFetch({ [`GET ${IMG}`]: png })
    render(<LessonContent content={`![A gopher](${IMG})`} />)

    expect(screen.getByRole('status')).toHaveTextContent('Loading image')
    const img = await screen.findByRole('img', { name: 'A gopher' })
    expect(img).toHaveAttribute('src', 'blob:test/1')
    expect(authHeader(f.calls(`GET ${IMG}`)[0][1])).toBe('Bearer t1')
    const blob = createObjectURL.mock.calls[0][0]
    expect(blob.type).toBe('image/png')
    expect(await blob.text()).toBe('png')
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('revokes the blob URL when the image leaves the page', async () => {
    mockFetch({ [`GET ${IMG}`]: png })
    const { unmount } = render(<LessonContent content={`![A gopher](${IMG})`} />)
    await screen.findByRole('img', { name: 'A gopher' })

    unmount()
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:test/1')
  })

  it('revokes the old URL when the source changes', async () => {
    mockFetch({ [`GET ${IMG}`]: png, [`GET ${OTHER}`]: png })
    const { rerender } = render(<LessonContent content={`![First](${IMG})`} />)
    await screen.findByRole('img', { name: 'First' })

    rerender(<LessonContent content={`![Second](${OTHER})`} />)
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:test/1')
    expect(await screen.findByRole('img', { name: 'Second' })).toHaveAttribute('src', 'blob:test/2')
  })

  it('never shows a revoked URL when the source changes back', async () => {
    let releaseOther!: () => void
    const otherGate = new Promise<void>((resolve) => (releaseOther = resolve))
    mockFetch({
      [`GET ${IMG}`]: png,
      [`GET ${OTHER}`]: async () => {
        await otherGate
        return png()
      },
    })
    const { rerender } = render(<LessonContent content={`![Pic](${IMG})`} />)
    await screen.findByRole('img', { name: 'Pic' })

    rerender(<LessonContent content={`![Pic](${OTHER})`} />)
    rerender(<LessonContent content={`![Pic](${IMG})`} />)
    for (const img of screen.queryAllByRole('img')) {
      expect(revokeObjectURL).not.toHaveBeenCalledWith(img.getAttribute('src'))
    }
    expect(await screen.findByRole('img', { name: 'Pic' })).toHaveAttribute('src', 'blob:test/2')
    releaseOther()
  })

  it('makes no blob URL for a load that finishes after the image left the page', async () => {
    let release!: () => void
    const gate = new Promise<void>((resolve) => (release = resolve))
    mockFetch({
      [`GET ${IMG}`]: async () => {
        await gate
        return png()
      },
    })
    const { unmount } = render(<LessonContent content={`![A gopher](${IMG})`} />)
    unmount()
    release()
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(createObjectURL).not.toHaveBeenCalled()
  })

  it('refreshes the token once on 401 and retries', async () => {
    setAccessToken('old')
    const f = mockFetch({
      [`GET ${IMG}`]: (init) => (authHeader(init) === 'Bearer new' ? png() : apiError(401, 'unauthenticated')),
      [REFRESH]: () => tokenResponse('new'),
    })
    render(<LessonContent content={`![A gopher](${IMG})`} />)

    expect(await screen.findByRole('img', { name: 'A gopher' })).toHaveAttribute('src', 'blob:test/1')
    expect(f.calls(REFRESH)).toHaveLength(1)
    expect(f.calls(`GET ${IMG}`)).toHaveLength(2)
  })

  it('shows the alt text when the image cannot be loaded', async () => {
    mockFetch({ [`GET ${IMG}`]: () => apiError(403, 'not_enrolled') })
    render(<LessonContent content={`![A gopher](${IMG})`} />)

    expect(await screen.findByText('Image: A gopher (could not be loaded)')).toBeInTheDocument()
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('says so when an image without alt text cannot be loaded', async () => {
    mockFetch({ [`GET ${IMG}`]: () => apiError(404, 'media_not_found') })
    render(<LessonContent content={`![](${IMG})`} />)
    expect(await screen.findByText('This image could not be loaded.')).toBeInTheDocument()
  })

  it('keeps a loaded image when a block is added above it', async () => {
    const f = mockFetch({ [`GET ${IMG}`]: png })
    const { rerender } = render(<LessonContent content={`![A gopher](${IMG})`} />)
    await screen.findByRole('img', { name: 'A gopher' })

    rerender(<LessonContent content={`# New heading

![A gopher](${IMG})`} />)
    expect(screen.getByRole('img', { name: 'A gopher' })).toHaveAttribute('src', 'blob:test/1')
    expect(f.calls(`GET ${IMG}`)).toHaveLength(1)
    expect(revokeObjectURL).not.toHaveBeenCalled()
  })

  it('keeps other same-origin images as plain <img>', async () => {
    const f = mockFetch({})
    render(<LessonContent content={'![Logo](/media/logo.png)\n\n![Old API](/api/v1/users/me)'} />)

    expect(screen.getByRole('img', { name: 'Logo' })).toHaveAttribute('src', '/media/logo.png')
    expect(screen.getByRole('img', { name: 'Old API' })).toHaveAttribute('src', '/api/v1/users/me')
    await waitFor(() => expect(f.fn).not.toHaveBeenCalled())
  })
})
