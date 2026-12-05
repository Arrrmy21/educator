import { render, screen, waitFor, within } from '@testing-library/react'
import type { ReactNode } from 'react'
import userEvent from '@testing-library/user-event'
import { Link, MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from '../App'
import { setAccessToken } from '../api/client'
import { apiError, authHeader, json, mockFetch, tokenResponse, type Route } from '../test/fetch'
import FakeHls from '../test/hls'

vi.mock('hls.js/light', () => import('../test/hls'))

afterEach(() => setAccessToken(null))

const C1 = 'c1000000-0000-0000-0000-000000000000'
const REFRESH = 'POST /api/v1/auth/refresh'
const LIST = 'GET /api/v1/content/courses'
const COURSE = `GET /api/v1/content/courses/${C1}`
const ENROLLMENT = `GET /api/v1/content/courses/${C1}/enrollment`
const ENROLL = `POST /api/v1/content/courses/${C1}/enroll`
const CONTENT = `GET /api/v1/content/courses/${C1}/content`

const session = { [REFRESH]: () => tokenResponse('t1') }
const course = (id: string, title: string) => ({ id, title, description: `About ${title}` })
const preview = {
  ...course(C1, 'Go basics'),
  lesson_count: 2,
  lessons: [
    { id: 'l2', title: 'Types', sort_order: 2 },
    { id: 'l1', title: 'Intro', sort_order: 1 },
  ],
}
const content = {
  ...course(C1, 'Go basics'),
  lessons: [
    { id: 'l2', title: 'Types', content: 'Ints and strings.', sort_order: 2, media: [] },
    { id: 'l1', title: 'Intro', content: '# Welcome\n\nHello there.\n\n![The gopher](/media/gopher.png)', sort_order: 1, media: [] },
  ],
}

function renderAt(path: string, extra?: ReactNode) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <App />
      {extra}
    </MemoryRouter>,
  )
}

describe('course list', () => {
  it('loads more courses with the cursor of the previous page', async () => {
    const f = mockFetch({
      ...session,
      [LIST]: (init) =>
        authHeader(init) === 'Bearer t1'
          ? json(200, { data: [course(C1, 'Go basics')], next_cursor: 'abc' })
          : apiError(401, 'unauthenticated'),
      [`${LIST}?cursor=abc`]: () => json(200, { data: [course('c2', 'SQL')], next_cursor: null }),
    })
    renderAt('/')
    expect(await screen.findByRole('link', { name: /Go basics/ })).toHaveAttribute('href', `/courses/${C1}`)

    await userEvent.setup().click(screen.getByRole('button', { name: 'Load more' }))

    expect(await screen.findByRole('link', { name: /SQL/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Go basics/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Load more' })).not.toBeInTheDocument()
    expect(f.calls(`${LIST}?cursor=abc`)).toHaveLength(1)
  })

  it('retries a failed "Load more" and appends the page', async () => {
    let calls = 0
    mockFetch({
      ...session,
      [LIST]: () => json(200, { data: [course(C1, 'Go basics')], next_cursor: 'abc' }),
      [`${LIST}?cursor=abc`]: () =>
        ++calls === 1 ? apiError(503, 'unavailable') : json(200, { data: [course('c2', 'SQL')], next_cursor: null }),
    })
    renderAt('/')
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Load more' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load courses")

    await user.click(screen.getByRole('button', { name: 'Try again' }))

    await screen.findByRole('link', { name: /SQL/ })
    expect(screen.getAllByRole('link', { name: /Go basics|SQL/ }).map((l) => l.querySelector('strong')?.textContent)).toEqual([
      'Go basics',
      'SQL',
    ])
  })

  it('says when there are no courses', async () => {
    mockFetch({ ...session, [LIST]: () => json(200, { data: [], next_cursor: null }) })
    renderAt('/')
    expect(await screen.findByText('No courses are published yet.')).toBeInTheDocument()
  })

  it('shows an error and retries', async () => {
    let calls = 0
    mockFetch({
      ...session,
      [LIST]: () => (++calls === 1 ? apiError(503, 'unavailable') : json(200, { data: [course(C1, 'Go basics')], next_cursor: null })),
    })
    renderAt('/')
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load courses")

    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }))

    expect(await screen.findByRole('link', { name: /Go basics/ })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('course page', () => {
  it('lists lessons and enrolls', async () => {
    const f = mockFetch({
      ...session,
      [COURSE]: () => json(200, preview),
      [ENROLLMENT]: () => json(200, { course_id: C1, enrolled: false }),
      [ENROLL]: () => json(201, { course_id: C1, enrolled_at: '2026-12-05T10:00:00Z' }),
    })
    renderAt(`/courses/${C1}`)
    expect(await screen.findByRole('heading', { name: 'Go basics' })).toBeInTheDocument()
    expect(screen.getByText('2 lessons')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Intro' })).not.toBeInTheDocument()

    await userEvent.setup().click(screen.getByRole('button', { name: 'Enroll' }))

    expect(await screen.findByText('Enrolled')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Start learning' })).toHaveAttribute('href', `/courses/${C1}/lessons/l1`)
    expect(screen.getByRole('link', { name: 'Intro' })).toBeInTheDocument()
    expect(f.calls(ENROLL)).toHaveLength(1)
  })

  it('shows the enrolled state without an Enroll button', async () => {
    mockFetch({
      ...session,
      [COURSE]: () => json(200, preview),
      [ENROLLMENT]: () => json(200, { course_id: C1, enrolled: true, enrolled_at: '2026-12-05T10:00:00Z' }),
    })
    renderAt(`/courses/${C1}`)
    expect(await screen.findByText('Enrolled')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Enroll' })).not.toBeInTheDocument()
  })

  it('treats an enrollment from another tab as enrolled', async () => {
    mockFetch({
      ...session,
      [COURSE]: () => json(200, preview),
      [ENROLLMENT]: () => json(200, { course_id: C1, enrolled: false }),
      [ENROLL]: () => apiError(409, 'already_enrolled'),
    })
    renderAt(`/courses/${C1}`)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Enroll' }))
    expect(await screen.findByText('Enrolled')).toBeInTheDocument()
  })

  it('shows an enroll failure and keeps the button', async () => {
    mockFetch({
      ...session,
      [COURSE]: () => json(200, preview),
      [ENROLLMENT]: () => json(200, { course_id: C1, enrolled: false }),
      [ENROLL]: () => apiError(503, 'unavailable'),
    })
    renderAt(`/courses/${C1}`)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Enroll' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't enroll")
    expect(screen.getByRole('button', { name: 'Enroll' })).toBeEnabled()
  })

  it('lists lessons in course order', async () => {
    mockFetch({
      ...session,
      [COURSE]: () => json(200, preview),
      [ENROLLMENT]: () => json(200, { course_id: C1, enrolled: true }),
    })
    renderAt(`/courses/${C1}`)
    const items = await screen.findAllByRole('listitem')
    expect(items.map((li) => li.textContent)).toEqual(['Intro', 'Types'])
  })

  it('shows an error and retries', async () => {
    let calls = 0
    mockFetch({
      ...session,
      [COURSE]: () => (++calls === 1 ? apiError(503, 'unavailable') : json(200, preview)),
      [ENROLLMENT]: () => json(200, { course_id: C1, enrolled: false }),
    })
    renderAt(`/courses/${C1}`)
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load this course")
    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('heading', { name: 'Go basics' })).toBeInTheDocument()
  })

  it('does not carry the enrolled state over to another course', async () => {
    const C2 = 'c2000000-0000-0000-0000-000000000000'
    mockFetch({
      ...session,
      [COURSE]: () => json(200, preview),
      [ENROLLMENT]: () => json(200, { course_id: C1, enrolled: false }),
      [ENROLL]: () => json(201, { course_id: C1, enrolled_at: '2026-12-05T10:00:00Z' }),
      [`GET /api/v1/content/courses/${C2}`]: () => json(200, { ...preview, id: C2, title: 'SQL' }),
      [`GET /api/v1/content/courses/${C2}/enrollment`]: () => json(200, { course_id: C2, enrolled: false }),
    })
    renderAt(`/courses/${C1}`, <Link to={`/courses/${C2}`}>Other course</Link>)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Enroll' }))
    await screen.findByText('Enrolled')

    await user.click(screen.getByRole('link', { name: 'Other course' }))

    expect(await screen.findByRole('heading', { name: 'SQL' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Enroll' })).toBeInTheDocument()
    expect(screen.queryByText('Enrolled')).not.toBeInTheDocument()
  })

  it('says when the course does not exist', async () => {
    mockFetch({
      ...session,
      [COURSE]: () => apiError(404, 'course_not_found'),
      [ENROLLMENT]: () => json(200, { course_id: C1, enrolled: false }),
    })
    renderAt(`/courses/${C1}`)
    expect(await screen.findByRole('heading', { name: 'Course not found' })).toBeInTheDocument()
  })
})

describe('lesson page', () => {
  const withContent = (route: Route) => mockFetch({ ...session, [CONTENT]: route })

  it('renders the lesson text and images in order', async () => {
    withContent(() => json(200, content))
    renderAt(`/courses/${C1}/lessons/l1`)

    expect(await screen.findByRole('heading', { level: 1, name: 'Intro' })).toBeInTheDocument()
    const body = screen.getByRole('heading', { level: 2, name: 'Welcome' }).parentElement!
    expect([...body.children].map((el) => el.tagName)).toEqual(['H2', 'P', 'IMG'])
    expect(screen.getByText('Hello there.')).toBeInTheDocument()
    expect(screen.getByRole('img', { name: 'The gopher' })).toHaveAttribute('src', '/media/gopher.png')

    const lessons = within(screen.getByRole('navigation', { name: 'Lessons' })).getAllByRole('link')
    expect(lessons.map((l) => l.textContent)).toEqual(['Go basics', 'Intro', 'Types'])
  })

  it('plays the lesson videos and shows video thumbnails in the lesson list', async () => {
    FakeHls.reset()
    const V1 = 'a1000000-0000-0000-0000-000000000001'
    const V2 = 'a2000000-0000-0000-0000-000000000002'
    const IMG = 'a3000000-0000-0000-0000-000000000003'
    const ready = (id: string, type: 'video' | 'image') => ({ id, type, status: 'ready' })
    const withVideos = {
      ...content,
      lessons: [
        { ...content.lessons[0], media: [ready(V2, 'video')] },
        { ...content.lessons[1], media: [ready(IMG, 'image'), ready(V1, 'video')] },
      ],
    }
    const thumb = () => new Response('jpg', { status: 200 })
    mockFetch({
      ...session,
      [CONTENT]: () => json(200, withVideos),
      [`GET /api/v1/media/${V1}/thumbnail`]: thumb,
      [`GET /api/v1/media/${V2}/thumbnail`]: thumb,
    })
    let made = 0
    Object.defineProperty(URL, 'createObjectURL', { value: () => `blob:${++made}`, configurable: true })
    Object.defineProperty(URL, 'revokeObjectURL', { value: () => undefined, configurable: true })
    try {
      renderAt(`/courses/${C1}/lessons/l1`)
      // Only the video gets a player; images are placed in the text by the editor.
      const video = await screen.findByLabelText('Intro video')
      await waitFor(() => expect(FakeHls.instances).toHaveLength(1))
      expect(FakeHls.instances[0].source).toBe(`/api/v1/media/courses/${C1}/${V1}/stream/index.m3u8`)
      expect(FakeHls.instances[0].media).toBe(video)
      // The player comes before the text.
      expect(video.compareDocumentPosition(screen.getByText('Hello there.')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()

      const nav = screen.getByRole('navigation', { name: 'Lessons' })
      await waitFor(() => expect(nav.querySelectorAll('img.thumb')).toHaveLength(2))
      // Decorative: the link is still named by the lesson title alone.
      expect(within(nav).getByRole('link', { name: 'Types' })).toBeInTheDocument()
    } finally {
      Reflect.deleteProperty(URL, 'createObjectURL')
      Reflect.deleteProperty(URL, 'revokeObjectURL')
    }
  })

  it('moves to the top and focuses the title when switching lessons', async () => {
    withContent(() => json(200, content))
    const scrollTo = vi.fn()
    vi.stubGlobal('scrollTo', scrollTo)
    renderAt(`/courses/${C1}/lessons/l1`)
    await screen.findByRole('heading', { level: 1, name: 'Intro' })
    scrollTo.mockClear()

    await userEvent.setup().click(screen.getByRole('link', { name: 'Types →' }))

    const title = await screen.findByRole('heading', { level: 1, name: 'Types' })
    expect(title).toHaveFocus()
    expect(scrollTo).toHaveBeenCalledWith(0, 0)
  })

  it('explains that enrollment is required (gateway 403)', async () => {
    withContent(() => apiError(403, 'not_enrolled'))
    renderAt(`/courses/${C1}/lessons/l1`)
    expect(await screen.findByRole('heading', { name: 'Enroll to read this course' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Go to the course page to enroll' })).toHaveAttribute('href', `/courses/${C1}`)
  })

  it('says when the lesson is gone', async () => {
    withContent(() => json(200, content))
    renderAt(`/courses/${C1}/lessons/removed`)
    expect(await screen.findByRole('heading', { name: 'Lesson not found' })).toBeInTheDocument()
  })

  it('shows an error and retries', async () => {
    let calls = 0
    withContent(() => (++calls === 1 ? new Response('<html>502</html>', { status: 502 }) : json(200, content)))
    renderAt(`/courses/${C1}/lessons/l1`)
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load this lesson")
    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Intro' })).toBeInTheDocument()
  })
})
