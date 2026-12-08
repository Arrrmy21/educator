import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from '../App'
import type { AdminCourseDetail, AdminLesson, LessonMedia } from '../api/admin'
import { setAccessToken } from '../api/client'
import { apiError, json, mockFetch, tokenResponse, type Route } from '../test/fetch'
import FakeHls from '../test/hls'
import { FakeXhr, stubXhr, xhrAt } from '../test/xhr'

vi.mock('hls.js/light', () => import('../test/hls'))

afterEach(() => {
  setAccessToken(null)
  vi.useRealTimers()
})

const C1 = 'c1000000-0000-0000-0000-000000000000'
const REFRESH = 'POST /api/v1/auth/refresh'
const ME = 'GET /api/v1/users/me'
const ADMIN_LIST = 'GET /api/v1/content/admin/courses'
const ADMIN_COURSE = `GET /api/v1/content/admin/courses/${C1}`
const STUDENT_LIST = 'GET /api/v1/content/courses'
const COURSE_STATS = `GET /api/v1/stats/courses/${C1}`

const user = (role: 'student' | 'admin') => ({ id: 'u1', email: `${role}@example.com`, role, created_at: '2026-12-01T00:00:00Z' })
const share = (count: number, percent: number) => ({ count, percent })
const courseStats = (overrides: object = {}) => ({
  course_id: C1,
  total_lessons: 2,
  enrolled: 4,
  not_started: share(1, 25),
  in_progress: share(2, 50),
  completed: share(1, 25),
  average_completion_percent: 50,
  lessons: [
    { lesson_id: 'l1', title: 'Intro', started: share(0, 0), completed: share(2, 50) },
    { lesson_id: 'l2', title: 'Types', started: share(1, 25), completed: share(1, 25) },
  ],
  ...overrides,
})
const asAdmin = {
  [REFRESH]: () => tokenResponse('t1'),
  [ME]: () => json(200, user('admin')),
  [COURSE_STATS]: () => json(200, courseStats()),
}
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

describe('lesson media', () => {
  const M1 = 'a1000000-0000-0000-0000-000000000001'
  const M2 = 'a2000000-0000-0000-0000-000000000002'
  const LESSON_PAGE = `/admin/courses/${C1}/lessons/l1`
  const ATTACH = 'POST /api/v1/content/lessons/l1/media'
  const media = (id: string, type: LessonMedia['type'], status: LessonMedia['status']): LessonMedia => ({ id, type, status })
  const withMedia = (items: LessonMedia[]) => detail([{ ...lesson('l1', 'Intro', 0, 'draft'), content: 'First.\n\nLast.', media: items }])
  const uploaded = (id: string) => ({ id, type: 'image', status: 'ready', content_type: 'image/png', size_bytes: 3, created_at: stamp })
  const png = () => new File(['png'], 'photo.png', { type: 'image/png' })

  async function chooseFile(file: File, applyAccept = true) {
    const u = userEvent.setup({ applyAccept })
    await u.upload(await screen.findByLabelText('Upload a video or image'), file)
    return u
  }

  it('uploads a file with progress, attaches it and shows it in the list', async () => {
    stubXhr()
    let items: LessonMedia[] = []
    const attach = recorder(() => {
      items = [media(M1, 'image', 'ready')]
      return json(201, items[0])
    })
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, withMedia(items)), [ATTACH]: attach.route })
    renderAt(LESSON_PAGE)
    expect(await screen.findByText('No media attached yet.')).toBeInTheDocument()
    // A plain change event: user-event refocuses the input after its emulated file dialog,
    // where a browser does so before the change event.
    const input = screen.getByLabelText('Upload a video or image')
    input.focus()
    fireEvent.change(input, { target: { files: [png()] } })

    const xhr = await xhrAt(0)
    // Focus moves to Cancel, since the file input is disabled while sending.
    expect(await screen.findByRole('button', { name: 'Cancel upload' })).toHaveFocus()
    xhr.progress(1, 2)
    expect(await screen.findByText('50%')).toBeInTheDocument()
    // The live region does not change with every progress event.
    const live = screen.getAllByRole('status').filter((el) => el.textContent?.startsWith('Uploading'))
    expect(live.map((el) => el.textContent)).toEqual(['Uploading photo.png…'])
    xhr.respond(201, uploaded(M1))

    const list = await screen.findByRole('list', { name: 'Attached media' })
    expect(list).toHaveTextContent('Image 1 · Ready')
    expect(attach.bodies).toEqual([{ media_id: M1 }])
    expect(screen.queryByText(/Uploading/)).not.toBeInTheDocument()
  })

  it('checks the file before sending it', async () => {
    stubXhr()
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, withMedia([])) })
    renderAt(LESSON_PAGE)
    await chooseFile(new File(['x'], 'notes.txt', { type: 'text/plain' }), false)

    expect(await screen.findByRole('alert')).toHaveTextContent('notes.txt must be an MP4 video or a JPEG or PNG image')
    expect(screen.getByLabelText('Upload a video or image')).toHaveAttribute('aria-invalid', 'true')
    expect(FakeXhr.sent).toHaveLength(0)
  })

  it("shows the server's reason for rejecting a file", async () => {
    stubXhr()
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, withMedia([])) })
    renderAt(LESSON_PAGE)
    await chooseFile(png())
    ;(await xhrAt(0)).respond(400, {
      error: { code: 'validation_failed', message: 'x', fields: { file: 'must be an MP4 video or a JPEG or PNG image' } },
    })
    expect(await screen.findByRole('alert')).toHaveTextContent('photo.png must be an MP4 video or a JPEG or PNG image')
  })

  it('cancels an upload', async () => {
    stubXhr()
    const f = mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, withMedia([])) })
    renderAt(LESSON_PAGE)
    const u = await chooseFile(png())
    const xhr = await xhrAt(0)
    await u.click(await screen.findByRole('button', { name: 'Cancel upload' }))

    expect(xhr.aborted).toBe(true)
    await waitFor(() => expect(screen.queryByText(/Uploading/)).not.toBeInTheDocument())
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(f.calls(ATTACH)).toHaveLength(0)
  })

  it('offers to attach again when attaching fails after the upload', async () => {
    stubXhr()
    let items: LessonMedia[] = []
    let attempts = 0
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, withMedia(items)),
      [ATTACH]: () => {
        if (++attempts === 1) return apiError(503, 'unavailable')
        items = [media(M1, null, 'processing')]
        return json(201, items[0])
      },
    })
    renderAt(LESSON_PAGE)
    const u = await chooseFile(png())
    ;(await xhrAt(0)).respond(201, uploaded(M1))

    expect(await screen.findByRole('alert')).toHaveTextContent('photo.png was uploaded but not attached to the lesson.')
    // Another upload would replace this one, and the uploaded file would never be attached.
    expect(screen.getByLabelText('Upload a video or image')).toBeDisabled()
    await u.click(screen.getByRole('button', { name: 'Try attaching again' }))
    expect(await screen.findByRole('list', { name: 'Attached media' })).toHaveTextContent('Media 1 · Processing…')
    expect(FakeXhr.sent).toHaveLength(1)
  })

  it('lets an unattached upload be dismissed', async () => {
    stubXhr()
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, withMedia([])), [ATTACH]: () => apiError(503, 'unavailable') })
    renderAt(LESSON_PAGE)
    const u = await chooseFile(png())
    ;(await xhrAt(0)).respond(201, uploaded(M1))
    await u.click(await screen.findByRole('button', { name: 'Dismiss' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Upload a video or image')).toBeEnabled()
  })

  it('keeps media actions usable while a background reload runs', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    let loads = 0
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: async () => {
        if (++loads > 1) await new Promise(() => {}) // the poll never answers
        return json(200, withMedia([media(M1, 'video', 'processing'), media(M2, 'image', 'ready')]))
      },
    })
    renderAt(LESSON_PAGE)
    const down = await screen.findByRole('button', { name: 'Move Video 1 down' })
    for (let i = 0; i < 10 && loads < 2; i++) await vi.advanceTimersByTimeAsync(1000)
    expect(loads).toBe(2)
    expect(down).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Detach Video 1' })).toBeEnabled()
  })

  it('reloads while media is processing until it is ready', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    let loads = 0
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, withMedia([media(M1, 'video', ++loads < 3 ? 'processing' : 'ready')])),
    })
    renderAt(LESSON_PAGE)
    const list = await screen.findByRole('list', { name: 'Attached media' })
    expect(list).toHaveTextContent('Video 1 · Processing')
    // Each reload schedules the next one only after it has rendered, so step through time.
    for (let i = 0; i < 30 && loads < 3; i++) await vi.advanceTimersByTimeAsync(1000)
    await waitFor(() => expect(screen.getByRole('list', { name: 'Attached media' })).toHaveTextContent('Video 1 · Ready'))

    await vi.advanceTimersByTimeAsync(20000)
    expect(loads).toBe(3)
  })

  it('reorders and detaches media', async () => {
    let items = [media(M1, 'image', 'ready'), media(M2, 'video', 'failed')]
    const reorder = recorder((init) => {
      const ids = (JSON.parse(String(init.body)) as { media_ids: string[] }).media_ids
      items = ids.map((id) => items.find((m) => m.id === id)!)
      return json(200, { media: items })
    })
    const detach = recorder(() => {
      items = items.filter((m) => m.id !== M1)
      return new Response(null, { status: 204 })
    })
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, withMedia(items)),
      'PUT /api/v1/content/lessons/l1/media': reorder.route,
      [`DELETE /api/v1/content/lessons/l1/media/${M1}`]: detach.route,
    })
    renderAt(LESSON_PAGE)
    const u = userEvent.setup()
    await u.click(await screen.findByRole('button', { name: 'Move Image 1 down' }))
    expect(await screen.findByRole('button', { name: 'Move Image 2 up' })).toBeEnabled()
    expect(reorder.bodies).toEqual([{ media_ids: [M2, M1] }])
    expect(screen.getByRole('list', { name: 'Attached media' })).toHaveTextContent(/Video 1 · Failed.*Image 2 · Ready/)

    const second = within(screen.getByRole('list', { name: 'Attached media' })).getAllByRole('listitem')[1]
    await u.click(within(second).getByRole('button', { name: 'Detach Image 2' }))
    await u.click(within(second).getByRole('button', { name: 'Detach media' }))
    await waitFor(() => expect(within(screen.getByRole('list', { name: 'Attached media' })).getAllByRole('listitem')).toHaveLength(1))
    expect(detach.bodies).toHaveLength(1)
  })

  it('appends the image when the text has not been edited yet', async () => {
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, withMedia([media(M1, 'image', 'ready')])) })
    renderAt(LESSON_PAGE)
    const content = (await screen.findByLabelText('Content')) as HTMLTextAreaElement
    // A browser keeps the caret where it likes until the field is used; Chrome puts it at 0.
    content.setSelectionRange(0, 0)

    await userEvent.setup().click(screen.getByRole('button', { name: 'Insert Image 1 into text' }))
    expect(content.value).toBe(`First.

Last.

![Describe the image](/api/v1/media/${M1}/thumbnail)`)
  })

  it('previews a ready video of a draft lesson', async () => {
    FakeHls.reset()
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, withMedia([media(M1, 'video', 'ready'), media(M2, 'video', 'processing')])),
      [`GET /api/v1/media/${M1}/thumbnail`]: () => apiError(404, 'media_not_found'),
    })
    renderAt(LESSON_PAGE)
    const u = userEvent.setup()
    const preview = await screen.findByRole('button', { name: 'Preview Video 1' })
    expect(preview).toHaveAttribute('aria-expanded', 'false')

    // Students get only ready videos; here a processing one shows the player's placeholder.
    await u.click(screen.getByRole('button', { name: 'Preview Video 2' }))
    expect(screen.getByText('This video is still being processed. Check back in a few minutes.')).toBeInTheDocument()
    expect(FakeHls.instances).toHaveLength(0)

    await u.click(preview)
    await waitFor(() => expect(FakeHls.instances).toHaveLength(1))
    expect(FakeHls.instances[0].source).toBe(`/api/v1/media/courses/${C1}/${M1}/stream/index.m3u8`)
    expect(screen.getByLabelText('Video 1 preview')).toBeInTheDocument()

    await u.click(screen.getByRole('button', { name: 'Hide preview of Video 1' }))
    expect(screen.queryByLabelText('Video 1 preview')).not.toBeInTheDocument()
    expect(FakeHls.instances[0].destroyed).toBe(true)
  })

  it('inserts an image at the cursor and selects its alt text', async () => {
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, withMedia([media(M1, 'image', 'ready'), media(M2, 'video', 'ready')])) })
    renderAt(LESSON_PAGE)
    const content = (await screen.findByLabelText('Content')) as HTMLTextAreaElement
    expect(screen.getAllByRole('button', { name: /^Insert .* into text$/ })).toHaveLength(1)
    const u = userEvent.setup()
    await u.click(content)
    content.setSelectionRange(6, 6) // right after "First."

    await userEvent.setup().click(screen.getByRole('button', { name: 'Insert Image 1 into text' }))
    expect(content.value).toBe(`First.\n\n![Describe the image](/api/v1/media/${M1}/thumbnail)\n\nLast.`)
    expect(content).toHaveFocus()
    expect(content.value.slice(content.selectionStart, content.selectionEnd)).toBe('Describe the image')
  })
})

function lessonTitles() {
  return within(screen.getByRole('list', { name: 'Lessons' }))
    .queryAllByRole('link')
    .map((l) => l.textContent)
}

describe('course statistics', () => {
  it('shows enrollment and progress on the course page', async () => {
    mockFetch({ ...asAdmin, [ADMIN_COURSE]: () => json(200, detail()) })
    renderAt(`/admin/courses/${C1}`)
    const list = await screen.findByLabelText('Course statistics')
    const pairs = within(list)
      .getAllByRole('term')
      .map((dt) => `${dt.textContent}: ${dt.nextElementSibling?.textContent}`)
    expect(pairs).toEqual([
      'Enrolled: 4',
      'Not started: 1 (25%)',
      'In progress: 2 (50%)',
      'Completed: 1 (25%)',
      'Average completion: 50%',
    ])
    const rows = within(screen.getByRole('table')).getAllByRole('row').slice(1)
    expect(rows.map((r) => r.textContent)).toEqual(['Intro0 (0%)2 (50%)', 'Types1 (25%)1 (25%)'])
    expect(screen.getByRole('progressbar', { name: 'Intro completed' })).toHaveAttribute('value', '50')
  })

  it('reloads the statistics on request and after an error', async () => {
    let calls = 0
    mockFetch({
      ...asAdmin,
      [ADMIN_COURSE]: () => json(200, detail()),
      [COURSE_STATS]: () => (++calls === 1 ? apiError(500, 'internal') : json(200, courseStats({ enrolled: calls }))),
    })
    renderAt(`/admin/courses/${C1}`)
    const user = userEvent.setup()
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load the statistics")
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('2', { selector: 'dd' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Refresh' }))
    expect(await screen.findByText('3', { selector: 'dd' })).toBeInTheDocument()
  })

  it("shows each course's figures in the list, asking once per course", async () => {
    const C2 = 'c2000000-0000-0000-0000-000000000000'
    const C3 = 'c3000000-0000-0000-0000-000000000000'
    const stats = (id: string, enrolled: number) => ({ ...courseStats({ course_id: id, enrolled }), lessons: undefined })
    const f = mockFetch({
      ...asAdmin,
      [ADMIN_LIST]: () => json(200, { data: [summary(C1, 'Go basics', 'published'), summary(C2, 'Draft', 'draft')], next_cursor: 'n1' }),
      [`${ADMIN_LIST}?cursor=n1`]: () => json(200, { data: [summary(C3, 'Later', 'published')], next_cursor: null }),
      [`GET /api/v1/stats/courses?ids=${C1},${C2}`]: () => json(200, { data: [stats(C1, 4), stats(C2, 0)] }),
      [`GET /api/v1/stats/courses?ids=${C3}`]: () => json(200, { data: [stats(C3, 9)] }),
    })
    renderAt('/admin')
    expect(await screen.findByText('4 enrolled · 1 (25%) completed · 50% average progress')).toBeInTheDocument()
    expect(screen.getByText('0 enrolled · 1 (25%) completed · 50% average progress')).toBeInTheDocument()
    await userEvent.setup().click(screen.getByRole('button', { name: 'Load more' }))
    expect(await screen.findByText('9 enrolled · 1 (25%) completed · 50% average progress')).toBeInTheDocument()
    expect(f.calls(`GET /api/v1/stats/courses?ids=${C1},${C2}`)).toHaveLength(1)
  })
})
