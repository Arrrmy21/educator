import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router'
import { afterEach, describe, expect, it } from 'vitest'
import { App } from '../App'
import type { AdminCourseDetail, AdminLesson } from '../api/admin'
import { setAccessToken } from '../api/client'
import { apiError, json, mockFetch, tokenResponse, type Route } from '../test/fetch'

afterEach(() => setAccessToken(null))

const C1 = 'c1000000-0000-0000-0000-000000000000'
const REFRESH = 'POST /api/v1/auth/refresh'
const ME = 'GET /api/v1/users/me'
const ADMIN_LIST = 'GET /api/v1/content/admin/courses'
const ADMIN_COURSE = `GET /api/v1/content/admin/courses/${C1}`
const STUDENT_LIST = 'GET /api/v1/content/courses'

const user = (role: 'student' | 'admin') => ({ id: 'u1', email: `${role}@example.com`, role, created_at: '2026-12-01T00:00:00Z' })
const asAdmin = { [REFRESH]: () => tokenResponse('t1'), [ME]: () => json(200, user('admin')) }
const asStudent = { [REFRESH]: () => tokenResponse('t1'), [ME]: () => json(200, user('student')) }

const stamp = '2026-12-05T10:00:00Z'
const summary = (id: string, title: string, status: 'draft' | 'published') => ({
  id,
  title,
  description: `About ${title}`,
  status,
  created_at: stamp,
  updated_at: stamp,
})
const lesson = (id: string, title: string, sortOrder: number, status: 'draft' | 'published' = 'draft'): AdminLesson => ({
  id,
  course_id: C1,
  title,
  content: `${title} body`,
  sort_order: sortOrder,
  status,
  created_at: stamp,
  updated_at: stamp,
  media: [],
})
const detail = (lessons: AdminLesson[] = []): AdminCourseDetail => ({ ...summary(C1, 'Go basics', 'draft'), lessons })

/** Records each request's parsed JSON body. */
function recorder(response: Route) {
  const bodies: unknown[] = []
  const route: Route = (init) => {
    bodies.push(init.body ? JSON.parse(String(init.body)) : undefined)
    return response(init)
  }
  return { route, bodies }
}

function ShowPath() {
  return <output data-testid="path">{useLocation().pathname}</output>
}

function renderAt(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <App />
      <ShowPath />
    </MemoryRouter>,
  )
}

const path = () => screen.getByTestId('path').textContent

describe('admin access', () => {
  it('shows the Admin link to admins only', async () => {
    mockFetch({ ...asAdmin, [STUDENT_LIST]: () => json(200, { data: [], next_cursor: null }) })
    renderAt('/')
    expect(await screen.findByRole('link', { name: 'Admin' })).toHaveAttribute('href', '/admin')
  })

  it('hides the Admin link from students and keeps them out of /admin', async () => {
    const f = mockFetch({ ...asStudent, [STUDENT_LIST]: () => json(200, { data: [], next_cursor: null }) })
    renderAt('/admin')
    expect(await screen.findByRole('heading', { name: 'Admins only' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument()
    expect(f.calls(ADMIN_LIST)).toHaveLength(0)
  })

  it('offers a retry when the account cannot be loaded', async () => {
    let calls = 0
    mockFetch({
      [REFRESH]: () => tokenResponse('t1'),
      [ME]: () => (++calls === 1 ? apiError(503, 'unavailable') : json(200, user('admin'))),
      [ADMIN_LIST]: () => json(200, { data: [], next_cursor: null }),
    })
    renderAt('/admin')
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load your account")
    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('heading', { name: 'Manage courses' })).toBeInTheDocument()
  })
})

it('ends the session when the signed-in user no longer exists', async () => {
  mockFetch({ [REFRESH]: () => tokenResponse('t1'), [ME]: () => apiError(404, 'user_not_found') })
  renderAt('/admin')
  expect(await screen.findByRole('heading', { name: 'Log in' })).toBeInTheDocument()
})

describe('admin course list', () => {
  it('lists drafts and published courses with their status and loads more', async () => {
    mockFetch({
      ...asAdmin,
      [ADMIN_LIST]: () => json(200, { data: [summary(C1, 'Go basics', 'draft')], next_cursor: 'abc' }),
      [`${ADMIN_LIST}?cursor=abc`]: () => json(200, { data: [summary('c2', 'SQL', 'published')], next_cursor: null }),
    })
    renderAt('/admin')
    const go = await screen.findByRole('link', { name: /Go basics/ })
    expect(go).toHaveAttribute('href', `/admin/courses/${C1}`)
    expect(go).toHaveTextContent('Draft')

    await userEvent.setup().click(screen.getByRole('button', { name: 'Load more' }))
    expect(await screen.findByRole('link', { name: /SQL/ })).toHaveTextContent('Published')
  })

  it('creates a draft course and opens it', async () => {
    const create = recorder(() => json(201, summary(C1, 'Go basics', 'draft')))
    mockFetch({
      ...asAdmin,
      [ADMIN_LIST]: () => json(200, { data: [], next_cursor: null }),
      'POST /api/v1/content/courses': create.route,
      [ADMIN_COURSE]: () => json(200, detail()),
    })
    renderAt('/admin')
    const form = await screen.findByRole('form', { name: 'New course' })
    const u = userEvent.setup()
    await u.type(within(form).getByLabelText('Title'), '  Go basics ')
    await u.type(within(form).getByLabelText('Description'), 'Types and functions')
    await u.click(within(form).getByRole('button', { name: 'Create draft course' }))

    expect(await screen.findByRole('heading', { level: 1, name: /Go basics/ })).toBeInTheDocument()
    expect(path()).toBe(`/admin/courses/${C1}`)
    expect(create.bodies).toEqual([{ title: 'Go basics', description: 'Types and functions' }])
  })

  it('checks the title before sending and shows server field errors', async () => {
    const create = recorder(() => apiError(400, 'validation_failed', { title: 'must be at most 200 characters' }))
    mockFetch({ ...asAdmin, [ADMIN_LIST]: () => json(200, { data: [], next_cursor: null }), 'POST /api/v1/content/courses': create.route })
    renderAt('/admin')
    const form = await screen.findByRole('form', { name: 'New course' })
    const u = userEvent.setup()

    await u.click(within(form).getByRole('button', { name: 'Create draft course' }))
    expect(within(form).getByText('Title is required')).toBeInTheDocument()
    expect(create.bodies).toHaveLength(0)

    expect(within(form).getByLabelText('Title')).toHaveFocus()

    await u.type(within(form).getByLabelText('Title'), 'Go')
    await u.click(within(form).getByRole('button', { name: 'Create draft course' }))
    expect(await within(form).findByText('Title must be at most 200 characters')).toBeInTheDocument()
    expect(within(form).getByLabelText('Title')).toHaveAttribute('aria-invalid', 'true')
    expect(within(form).getByLabelText('Title')).toHaveFocus()
  })
})

describe('admin course page', () => {
  it('saves the course details and status', async () => {
    let course = detail()
    const put = recorder((init) => {
      const body = JSON.parse(String(init.body)) as { title: string; description: string; status: 'draft' | 'published' }
      course = { ...course, ...body, updated_at: '2026-12-05T11:00:00Z' }
      return json(200, course)
    })
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, course), [`PUT /api/v1/content/courses/${C1}`]: put.route })
    renderAt(`/admin/courses/${C1}`)
    const form = await screen.findByRole('form', { name: 'Course details' })
    const u = userEvent.setup()
    await u.clear(within(form).getByLabelText('Title'))
    await u.type(within(form).getByLabelText('Title'), 'Go fundamentals')
    await u.selectOptions(within(form).getByLabelText('Status'), 'published')
    await u.click(within(form).getByRole('button', { name: 'Save course' }))

    expect(await screen.findByRole('heading', { level: 1, name: /Go fundamentals.*Published/ })).toBeInTheDocument()
    expect(put.bodies).toEqual([{ title: 'Go fundamentals', description: 'About Go basics', status: 'published' }])
    expect(screen.getByRole('link', { name: 'View as a student' })).toHaveAttribute('href', `/courses/${C1}`)
  })

  it('deletes the course only after confirmation', async () => {
    const del = recorder(() => new Response(null, { status: 204 }))
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, detail()),
      [`DELETE /api/v1/content/courses/${C1}`]: del.route,
      [ADMIN_LIST]: () => json(200, { data: [], next_cursor: null }),
    })
    renderAt(`/admin/courses/${C1}`)
    const u = userEvent.setup()
    await u.click(await screen.findByRole('button', { name: 'Delete course' }))
    expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus()
    await u.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByRole('button', { name: 'Delete course' })).toHaveFocus()
    expect(del.bodies).toHaveLength(0)

    await u.click(screen.getByRole('button', { name: 'Delete course' }))
    expect(screen.getByRole('group', { name: /Delete "Go basics"\?/ })).toBeInTheDocument()
    await u.click(screen.getByRole('button', { name: 'Delete' }))

    expect(await screen.findByRole('heading', { name: 'Manage courses' })).toBeInTheDocument()
    expect(path()).toBe('/admin')
    expect(del.bodies).toHaveLength(1)
  })

  it('links a status error to the status field', async () => {
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, detail()),
      [`PUT /api/v1/content/courses/${C1}`]: () => apiError(400, 'validation_failed', { status: 'must be draft or published' }),
    })
    renderAt(`/admin/courses/${C1}`)
    const form = await screen.findByRole('form', { name: 'Course details' })
    await userEvent.setup().click(within(form).getByRole('button', { name: 'Save course' }))

    const status = within(form).getByLabelText('Status')
    await waitFor(() => expect(status).toHaveAttribute('aria-invalid', 'true'))
    expect(status).toHaveAccessibleDescription(/Status must be draft or published/)
    expect(status).toHaveFocus()
  })

  it('says when the course does not exist', async () => {
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => apiError(404, 'course_not_found') })
    renderAt(`/admin/courses/${C1}`)
    expect(await screen.findByRole('heading', { name: 'Course not found' })).toBeInTheDocument()
  })

  it('moves a lesson down, renumbering positions', async () => {
    // Positions 0, 0, 5: a tie and a gap left by earlier edits.
    let lessons = [lesson('l1', 'Intro', 0), lesson('l2', 'Types', 0), lesson('l3', 'Funcs', 5)]
    const puts: { id: string; body: { sort_order: number } }[] = []
    const putLesson =
      (id: string): Route =>
      (init) => {
        const body = JSON.parse(String(init.body)) as AdminLesson
        puts.push({ id, body })
        lessons = lessons.map((l) => (l.id === id ? { ...l, ...body } : l))
        return json(200, lessons.find((l) => l.id === id))
      }
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, detail([...lessons].sort((a, b) => a.sort_order - b.sort_order))),
      'PUT /api/v1/content/lessons/l1': putLesson('l1'),
      'PUT /api/v1/content/lessons/l2': putLesson('l2'),
      'PUT /api/v1/content/lessons/l3': putLesson('l3'),
    })
    renderAt(`/admin/courses/${C1}`)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Move "Intro" down' }))

    await waitFor(() => expect(lessonTitles()).toEqual(['Types', 'Intro', 'Funcs']))
    expect(puts.map((p) => [p.id, p.body.sort_order])).toEqual([
      ['l1', 1],
      ['l3', 2],
    ])
    expect(puts[0].body).toEqual({ title: 'Intro', content: 'Intro body', sort_order: 1, status: 'draft' })
    expect(screen.getByRole('button', { name: 'Move "Types" up' })).toBeDisabled()
  })

  it('keeps lesson actions disabled until the changed course has loaded', async () => {
    let lessons = [lesson('l1', 'Intro', 0), lesson('l2', 'Types', 1)]
    let releaseReload: (() => void) | null = null
    let loads = 0
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: async () => {
        if (++loads === 2) await new Promise<void>((resolve) => (releaseReload = resolve))
        return json(200, detail(lessons))
      },
      'PUT /api/v1/content/lessons/l1': (init) => {
        lessons = [{ ...lessons[0], ...(JSON.parse(String(init.body)) as object) }, lessons[1]]
        return json(200, lessons[0])
      },
    })
    renderAt(`/admin/courses/${C1}`)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Publish "Intro"' }))

    await waitFor(() => expect(releaseReload).not.toBeNull())
    expect(screen.getByRole('button', { name: 'Publish "Intro"' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Move "Types" up' })).toBeDisabled()
    releaseReload!()
    expect(await screen.findByRole('button', { name: 'Unpublish "Intro"' })).toBeEnabled()
  })

  it('does not stay "Saving…" when reloading after a save fails', async () => {
    let loads = 0
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => (++loads === 1 ? json(200, detail()) : apiError(503, 'unavailable')),
      [`PUT /api/v1/content/courses/${C1}`]: () => json(200, summary(C1, 'Go basics', 'draft')),
    })
    renderAt(`/admin/courses/${C1}`)
    const form = await screen.findByRole('form', { name: 'Course details' })
    await userEvent.setup().click(within(form).getByRole('button', { name: 'Save course' }))

    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load the latest version of this course")
    expect(within(form).getByRole('button', { name: 'Save course' })).toBeEnabled()
  })

  it('publishes and deletes lessons', async () => {
    let lessons = [lesson('l1', 'Intro', 0)]
    const put = recorder((init) => {
      lessons = [{ ...lessons[0], ...(JSON.parse(String(init.body)) as object) }]
      return json(200, lessons[0])
    })
    const del = recorder(() => {
      lessons = []
      return new Response(null, { status: 204 })
    })
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, detail(lessons)),
      'PUT /api/v1/content/lessons/l1': put.route,
      'DELETE /api/v1/content/lessons/l1': del.route,
    })
    renderAt(`/admin/courses/${C1}`)
    const u = userEvent.setup()
    await u.click(await screen.findByRole('button', { name: 'Publish "Intro"' }))
    expect(await screen.findByRole('button', { name: 'Unpublish "Intro"' })).toBeInTheDocument()
    expect(put.bodies).toEqual([{ title: 'Intro', content: 'Intro body', sort_order: 0, status: 'published' }])

    await u.click(screen.getByRole('button', { name: 'Delete' }))
    await u.click(screen.getByRole('button', { name: 'Delete lesson' }))
    expect(await screen.findByText('No lessons yet. Add the first one below.')).toBeInTheDocument()
    expect(del.bodies).toHaveLength(1)
  })

  it('shows a failed lesson action and keeps the page', async () => {
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, detail([lesson('l1', 'Intro', 0)])),
      'PUT /api/v1/content/lessons/l1': () => apiError(404, 'lesson_not_found'),
    })
    renderAt(`/admin/courses/${C1}`)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Publish "Intro"' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('This lesson no longer exists.')
    expect(screen.getByRole('link', { name: 'Intro' })).toBeInTheDocument()
  })

  it('adds a lesson and opens its editor', async () => {
    let lessons: AdminLesson[] = []
    const create = recorder(() => {
      lessons = [lesson('l9', 'Generics', 0)]
      return json(201, lessons[0])
    })
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, detail(lessons)),
      [`POST /api/v1/content/courses/${C1}/lessons`]: create.route,
    })
    renderAt(`/admin/courses/${C1}`)
    const form = await screen.findByRole('form', { name: 'New lesson' })
    const u = userEvent.setup()
    await u.type(within(form).getByLabelText('Lesson title'), 'Generics')
    await u.click(within(form).getByRole('button', { name: 'Add draft lesson' }))

    expect(await screen.findByRole('form', { name: 'Lesson' })).toBeInTheDocument()
    expect(path()).toBe(`/admin/courses/${C1}/lessons/l9`)
    expect(create.bodies).toEqual([{ title: 'Generics', content: '' }])
  })
})

describe('admin lesson editor', () => {
  it('previews the text as students will see it and saves it', async () => {
    let lessons = [lesson('l1', 'Intro', 3, 'published')]
    const put = recorder((init) => {
      lessons = [{ ...lessons[0], ...(JSON.parse(String(init.body)) as object) }]
      return json(200, lessons[0])
    })
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, detail(lessons)), 'PUT /api/v1/content/lessons/l1': put.route })
    renderAt(`/admin/courses/${C1}/lessons/l1`)
    const form = await screen.findByRole('form', { name: 'Lesson' })
    const preview = screen.getByRole('region', { name: 'Preview' })
    const u = userEvent.setup()

    await u.clear(within(form).getByLabelText('Content'))
    await u.type(within(form).getByLabelText('Content'), '# Welcome{enter}{enter}First paragraph.')
    expect(within(preview).getByRole('heading', { level: 2, name: 'Welcome' })).toBeInTheDocument()
    expect(within(preview).getByText('First paragraph.')).toBeInTheDocument()

    await u.click(within(form).getByRole('button', { name: 'Save lesson' }))
    expect(await within(form).findByRole('status')).toHaveTextContent('Saved.')
    expect(put.bodies).toEqual([{ title: 'Intro', content: '# Welcome\n\nFirst paragraph.', sort_order: 3, status: 'published' }])
  })

  it('shows server field errors', async () => {
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, detail([lesson('l1', 'Intro', 0)])),
      'PUT /api/v1/content/lessons/l1': () => apiError(400, 'validation_failed', { content: 'must not contain NUL characters' }),
    })
    renderAt(`/admin/courses/${C1}/lessons/l1`)
    const form = await screen.findByRole('form', { name: 'Lesson' })
    await userEvent.setup().click(within(form).getByRole('button', { name: 'Save lesson' }))
    expect(await within(form).findByText('Content must not contain NUL characters')).toBeInTheDocument()
  })

  it('shows a failed reload after saving', async () => {
    let loads = 0
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => (++loads === 1 ? json(200, detail([lesson('l1', 'Intro', 0)])) : apiError(503, 'unavailable')),
      'PUT /api/v1/content/lessons/l1': () => json(200, lesson('l1', 'Intro', 0)),
    })
    renderAt(`/admin/courses/${C1}/lessons/l1`)
    const form = await screen.findByRole('form', { name: 'Lesson' })
    await userEvent.setup().click(within(form).getByRole('button', { name: 'Save lesson' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load the latest version of this lesson")
  })

  it('says when the lesson is not in the course', async () => {
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, detail([])) })
    renderAt(`/admin/courses/${C1}/lessons/l1`)
    expect(await screen.findByRole('heading', { name: 'Lesson not found' })).toBeInTheDocument()
  })
})

function lessonTitles() {
  return within(screen.getByRole('list', { name: 'Lessons' }))
    .queryAllByRole('link')
    .map((l) => l.textContent)
}
