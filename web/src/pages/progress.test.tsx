import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it } from 'vitest'
import { App } from '../App'
import { setAccessToken } from '../api/client'
import { apiError, json, mockFetch, tokenResponse } from '../test/fetch'

afterEach(() => setAccessToken(null))

const C1 = 'c1000000-0000-0000-0000-000000000000'
const REFRESH = 'POST /api/v1/auth/refresh'
const CONTENT = `GET /api/v1/content/courses/${C1}/content`
const COURSE_PROGRESS = `GET /api/v1/users/me/progress/${C1}`
const MY_PROGRESS = 'GET /api/v1/users/me/progress'
const RECORD = 'POST /api/v1/progress'

const session = { [REFRESH]: () => tokenResponse('t1') }
const content = {
  id: C1,
  title: 'Go basics',
  description: '',
  lessons: [
    { id: 'l1', title: 'Intro', content: 'Hello.', sort_order: 1, media: [] },
    { id: 'l2', title: 'Types', content: 'Ints.', sort_order: 2, media: [] },
  ],
}
const courseProgress = (overrides: object = {}) => ({
  course_id: C1,
  title: 'Go basics',
  enrolled_at: '2026-12-05T10:00:00Z',
  total_lessons: 2,
  completed_lessons: 1,
  completion_percent: 50,
  completed: false,
  lessons: [
    { lesson_id: 'l1', title: 'Intro', status: 'completed', completed_at: '2026-12-05T11:00:00Z' },
    { lesson_id: 'l2', title: 'Types', status: 'not_started' },
  ],
  ...overrides,
})

function renderAt(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  )
}

const lessonLinks = () =>
  within(screen.getByRole('navigation', { name: 'Lessons' }))
    .getAllByRole('link')
    .slice(1)
    .map((l) => l.textContent)

describe('marking lessons', () => {
  it('marks a lesson as completed', async () => {
    const f = mockFetch({
      ...session,
      [CONTENT]: () => json(200, content),
      [COURSE_PROGRESS]: () => json(200, courseProgress()),
      [RECORD]: () => json(200, { lesson_id: 'l2', status: 'completed' }),
    })
    renderAt(`/courses/${C1}/lessons/l2`)
    await screen.findByRole('heading', { level: 1, name: 'Types' })
    await screen.findByText(/✓/)
    expect(lessonLinks()).toEqual(['Intro ✓ (completed)', 'Types'])
    expect(screen.getByRole('link', { name: 'Intro (completed)' })).toBeInTheDocument()

    await userEvent.setup().click(screen.getByRole('button', { name: 'Mark as completed' }))

    // Announced, and focus stays on the control rather than falling back to <body>.
    const status = await screen.findByRole('status')
    expect(status).toHaveTextContent('Completed')
    expect(status).toHaveFocus()
    expect(screen.queryByRole('button', { name: 'Mark as completed' })).not.toBeInTheDocument()
    expect(lessonLinks()).toEqual(['Intro ✓ (completed)', 'Types ✓ (completed)'])
    expect(JSON.parse(f.calls(RECORD)[0][1]?.body as string)).toEqual({ lesson_id: 'l2', status: 'completed' })
  })

  it('shows a completed lesson as completed', async () => {
    mockFetch({ ...session, [CONTENT]: () => json(200, content), [COURSE_PROGRESS]: () => json(200, courseProgress()) })
    renderAt(`/courses/${C1}/lessons/l1`)
    expect(await screen.findByText('Completed')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Mark as completed' })).not.toBeInTheDocument()
  })

  it('still offers marking while Core has not seen the enrollment, and explains a refusal', async () => {
    mockFetch({
      ...session,
      [CONTENT]: () => json(200, content),
      [COURSE_PROGRESS]: () => apiError(403, 'not_enrolled'),
      [RECORD]: () => apiError(403, 'not_enrolled'),
    })
    renderAt(`/courses/${C1}/lessons/l1`)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Mark as completed' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Your progress can't be saved yet. Try again in a moment.")
    expect(screen.getByRole('button', { name: 'Mark as completed' })).toBeEnabled()
  })

  it('explains a refusal for a lesson Core does not know yet', async () => {
    mockFetch({
      ...session,
      [CONTENT]: () => json(200, content),
      [COURSE_PROGRESS]: () => json(200, courseProgress()),
      [RECORD]: () => apiError(404, 'lesson_not_found'),
    })
    renderAt(`/courses/${C1}/lessons/l2`)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Mark as completed' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Your progress can't be saved yet. Try again in a moment.")
  })

  it('shows other save failures', async () => {
    mockFetch({
      ...session,
      [CONTENT]: () => json(200, content),
      [COURSE_PROGRESS]: () => json(200, courseProgress()),
      [RECORD]: () => apiError(503, 'unavailable'),
    })
    renderAt(`/courses/${C1}/lessons/l2`)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Mark as completed' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save your progress")
  })
})

describe('my courses', () => {
  it('lists enrolled courses with progress and marks completed ones', async () => {
    mockFetch({
      ...session,
      [MY_PROGRESS]: () =>
        json(200, {
          data: [
            courseProgress(),
            courseProgress({
              course_id: 'c2',
              title: 'SQL',
              total_lessons: 1,
              completed_lessons: 1,
              completion_percent: 100,
              completed: true,
            }),
            courseProgress({ course_id: 'c3', title: '', total_lessons: 0, completed_lessons: 0, completion_percent: 0, lessons: [] }),
          ],
          next_cursor: null,
        }),
    })
    renderAt('/my-courses')

    const go = await screen.findByRole('link', { name: /Go basics/ })
    expect(go).toHaveAttribute('href', `/courses/${C1}`)
    expect(within(go).getByRole('progressbar')).toHaveAttribute('value', '50')
    expect(go).toHaveTextContent('1 of 2 lessons completed · 50%')
    expect(within(go).queryByText('Completed')).not.toBeInTheDocument()

    const sql = screen.getByRole('link', { name: /SQL/ })
    expect(within(sql).getByText('Completed')).toBeInTheDocument()
    expect(within(sql).getByRole('progressbar')).toHaveAttribute('value', '100')

    expect(screen.getByText('Course details are on their way…')).toBeInTheDocument()
  })

  it('points to the catalog when there are no enrollments', async () => {
    mockFetch({ ...session, [MY_PROGRESS]: () => json(200, { data: [], next_cursor: null }) })
    renderAt('/my-courses')
    expect(await screen.findByRole('link', { name: 'Browse courses' })).toHaveAttribute('href', '/')
  })

  it('loads more and retries errors', async () => {
    let calls = 0
    mockFetch({
      ...session,
      [MY_PROGRESS]: () => (++calls === 1 ? apiError(503, 'unavailable') : json(200, { data: [courseProgress()], next_cursor: 'n' })),
      [`${MY_PROGRESS}?cursor=n`]: () =>
        json(200, { data: [courseProgress({ course_id: 'c2', title: 'SQL' })], next_cursor: null }),
    })
    renderAt('/my-courses')
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Try again' }))
    await user.click(await screen.findByRole('button', { name: 'Load more' }))
    expect(await screen.findByRole('link', { name: /SQL/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Go basics/ })).toBeInTheDocument()
  })
})
