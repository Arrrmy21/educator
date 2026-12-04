import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it } from 'vitest'
import { App } from './App'
import { setAccessToken } from './api/client'
import { apiError, authHeader, json, mockFetch, tokenResponse, type Route } from './test/fetch'

afterEach(() => setAccessToken(null))

const REFRESH = 'POST /api/v1/auth/refresh'
const LOGIN = 'POST /api/v1/auth/login'
const REGISTER = 'POST /api/v1/auth/register'
const LOGOUT = 'POST /api/v1/auth/logout'
const ME = 'GET /api/v1/users/me'
const COURSES = 'GET /api/v1/content/courses'
// Like meFor: proves the first request after login carries the new token.
const noCourses: Route = (init) =>
  authHeader(init) === 'Bearer t1' ? json(200, { data: [], next_cursor: null }) : apiError(401, 'unauthenticated')

const alice = { id: 'u1', email: 'alice@example.com', role: 'student', created_at: '2026-12-04T12:00:00Z' }
const noSession: Route = () => apiError(401, 'invalid_refresh_token')
const meFor =
  (token: string): Route =>
  (init) =>
    authHeader(init) === `Bearer ${token}` ? json(200, alice) : apiError(401, 'unauthenticated')

function renderAt(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  )
}

async function fillAndSubmit(email: string, password: string, button: string) {
  const user = userEvent.setup()
  if (email) await user.type(screen.getByLabelText('Email'), email)
  if (password) await user.type(screen.getByLabelText('Password'), password)
  await user.click(screen.getByRole('button', { name: button }))
}

describe('session restore', () => {
  it('shows the profile when the refresh cookie is valid', async () => {
    mockFetch({ [REFRESH]: () => tokenResponse('t1'), [ME]: meFor('t1') })
    renderAt('/profile')
    expect(await screen.findByText('alice@example.com')).toBeInTheDocument()
    expect(screen.getByText('student')).toBeInTheDocument()
  })

  it('sends visitors without a session to the login page', async () => {
    mockFetch({ [REFRESH]: noSession })
    renderAt('/')
    expect(await screen.findByRole('heading', { name: 'Log in' })).toBeInTheDocument()
  })

  it('treats a deleted user as logged out', async () => {
    mockFetch({ [REFRESH]: () => tokenResponse('t1'), [ME]: () => apiError(404, 'user_not_found') })
    renderAt('/profile')
    expect(await screen.findByRole('heading', { name: 'Log in' })).toBeInTheDocument()
  })
})

describe('login', () => {
  it('logs in and shows the profile', async () => {
    const f = mockFetch({ [REFRESH]: noSession, [LOGIN]: () => tokenResponse('t1'), [ME]: meFor('t1') })
    renderAt('/profile')
    await screen.findByRole('heading', { name: 'Log in' })

    await fillAndSubmit('alice@example.com', 'correct horse', 'Log in')

    expect(await screen.findByText('alice@example.com')).toBeInTheDocument()
    expect(JSON.parse(f.calls(LOGIN)[0][1]?.body as string)).toEqual({ email: 'alice@example.com', password: 'correct horse' })
  })

  it('validates in the browser before sending anything', async () => {
    const f = mockFetch({ [REFRESH]: noSession })
    renderAt('/login')
    await fillAndSubmit('', '', 'Log in')

    expect(screen.getByText('Email is required')).toBeInTheDocument()
    expect(screen.getByText('Password is required')).toBeInTheDocument()
    expect(f.calls(LOGIN)).toHaveLength(0)
  })

  it.each([
    ['wrong credentials', () => apiError(401, 'invalid_credentials'), 'Wrong email or password.'],
    ['rate limited', () => new Response('<html>429</html>', { status: 429 }), 'Too many attempts. Wait a few seconds and try again.'],
    ['service down', () => apiError(503, 'unavailable'), 'The service is temporarily unavailable. Try again in a moment.'],
  ])('shows an error when %s', async (_name, response, message) => {
    mockFetch({ [REFRESH]: noSession, [LOGIN]: response })
    renderAt('/login')
    await fillAndSubmit('alice@example.com', 'whatever1', 'Log in')

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(screen.getByRole('button', { name: 'Log in' })).toBeEnabled()
  })
})

describe('register', () => {
  it('creates the account, logs in and shows the course catalog', async () => {
    const f = mockFetch({
      [REFRESH]: noSession,
      [REGISTER]: () => json(201, alice),
      [LOGIN]: () => tokenResponse('t1'),
      [COURSES]: noCourses,
    })
    renderAt('/register')
    await fillAndSubmit('alice@example.com', 'correct horse', 'Register')

    expect(await screen.findByRole('heading', { name: 'Courses' })).toBeInTheDocument()
    expect(f.calls(REGISTER)).toHaveLength(1)
  })

  it('checks password length in the browser', async () => {
    const f = mockFetch({ [REFRESH]: noSession })
    renderAt('/register')
    await fillAndSubmit('alice@example.com', 'short', 'Register')

    expect(screen.getByText('Password must be at least 8 characters')).toBeInTheDocument()
    expect(f.calls(REGISTER)).toHaveLength(0)
  })

  it('shows a taken email next to the field', async () => {
    mockFetch({ [REFRESH]: noSession, [REGISTER]: () => apiError(409, 'email_taken') })
    renderAt('/register')
    await fillAndSubmit('alice@example.com', 'correct horse', 'Register')

    expect(await screen.findByText('Email is already registered')).toBeInTheDocument()
    expect(screen.getByLabelText('Email')).toHaveAttribute('aria-invalid', 'true')
  })

  it('shows server validation messages per field', async () => {
    mockFetch({
      [REFRESH]: noSession,
      [REGISTER]: () => apiError(400, 'validation_failed', { email: 'must be a valid email address' }),
    })
    renderAt('/register')
    await fillAndSubmit('a@b', 'correct horse', 'Register')

    expect(await screen.findByText('Email must be a valid email address')).toBeInTheDocument()
  })

  it('sends the user to log in when the login after registering fails', async () => {
    mockFetch({ [REFRESH]: noSession, [REGISTER]: () => json(201, alice), [LOGIN]: () => new Response('', { status: 429 }) })
    renderAt('/register')
    await fillAndSubmit('alice@example.com', 'correct horse', 'Register')

    expect(await screen.findByRole('heading', { name: 'Log in' })).toBeInTheDocument()
    expect(screen.getByText('Account created. Log in to continue.')).toBeInTheDocument()
  })
})

describe('logout', () => {
  it('revokes the session and returns to the login page', async () => {
    const f = mockFetch({
      [REFRESH]: () => tokenResponse('t1'),
      [ME]: meFor('t1'),
      [LOGOUT]: () => new Response(null, { status: 204 }),
    })
    renderAt('/profile')
    await screen.findByText('alice@example.com')

    await userEvent.setup().click(screen.getByRole('button', { name: 'Log out' }))

    expect(await screen.findByRole('heading', { name: 'Log in' })).toBeInTheDocument()
    expect(f.calls(LOGOUT)).toHaveLength(1)
  })
})

describe('session races', () => {
  it('keeps a login when the startup refresh fails after it', async () => {
    let releaseRefresh!: () => void
    const refreshGate = new Promise<void>((resolve) => (releaseRefresh = resolve))
    mockFetch({
      [REFRESH]: async () => {
        await refreshGate
        return apiError(503, 'unavailable')
      },
      [LOGIN]: () => tokenResponse('t1'),
      [COURSES]: noCourses,
    })
    renderAt('/login')
    await fillAndSubmit('alice@example.com', 'correct horse', 'Log in')
    expect(await screen.findByRole('heading', { name: 'Courses' })).toBeInTheDocument()

    releaseRefresh()
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(screen.getByRole('heading', { name: 'Courses' })).toBeInTheDocument()
  })

  it('stays logged in and says so when the logout fails', async () => {
    mockFetch({
      [REFRESH]: () => tokenResponse('t1'),
      [ME]: meFor('t1'),
      [LOGOUT]: () => new Response('<html>429</html>', { status: 429 }),
    })
    renderAt('/profile')
    await screen.findByText('alice@example.com')

    await userEvent.setup().click(screen.getByRole('button', { name: 'Log out' }))

    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't log out")
    expect(screen.getByText('alice@example.com')).toBeInTheDocument()
  })
})

it('moves focus to the first invalid field', async () => {
  mockFetch({ [REFRESH]: noSession })
  renderAt('/login')
  await fillAndSubmit('', '', 'Log in')
  expect(screen.getByLabelText('Email')).toHaveFocus()
})

it('shows a not-found page for unknown paths', async () => {
  mockFetch({ [REFRESH]: noSession })
  renderAt('/nope')
  expect(await screen.findByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
})
