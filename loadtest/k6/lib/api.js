// A student's HTTP client: the same requests the web UI makes, tagged so results
// group by endpoint pattern (name) and by request kind (api, playlist, segment, image).

import http from 'k6/http'
import { check, sleep } from 'k6'
import { Counter } from 'k6/metrics'
import { AUTH_INTERVAL_SECONDS, BASE_URL, LOADTEST_KEY, PASSWORD } from './config.js'

// Access tokens live 15 minutes; renew with margin for a long video segment loop.
const TOKEN_MAX_AGE_MS = 13 * 60 * 1000
const MAX_AUTH_ATTEMPTS = 10

// 429s from the gateway's auth limit, retried below; any at all means the pacing is off.
export const authRateLimited = new Counter('auth_rate_limited')

// Built once in the init context and shared by all requests.
const expect = {
  ok: http.expectedStatuses(200),
  createdOrExists: http.expectedStatuses(201, 409),
  okOrNotEnrolledYet: http.expectedStatuses(200, 403),
  okOrRateLimited: http.expectedStatuses(200, 429),
  okOrUnauthorizedOrRateLimited: http.expectedStatuses(200, 401, 429),
  createdOrExistsOrRateLimited: http.expectedStatuses(201, 409, 429),
}

// discardBody drops the response body (segments, images): only status and timings
// are used, and k6 would otherwise keep every body in memory.
export function request(method, path, { token, body, name, kind = 'api', expected = expect.ok, discardBody = false, headers: extra = {} } = {}) {
  const headers = { ...extra }
  if (token) headers.Authorization = `Bearer ${token}`
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  return http.request(method, BASE_URL + path, body === undefined ? null : JSON.stringify(body), {
    headers,
    tags: { name: name || `${method} ${path}`, kind },
    responseCallback: expected,
    responseType: discardBody ? 'none' : 'text',
  })
}

// Only auth requests are rate limited, so only they carry the load-test key.
const authHeaders = LOADTEST_KEY ? { 'X-Loadtest-Key': LOADTEST_KEY } : {}

// authRequest retries a 429 from the gateway's auth limit after a pause, so a burst of
// VUs renewing their tokens at once slows down instead of failing.
function authRequest(path, email, name, expected, okStatuses) {
  for (let attempt = 1; attempt <= MAX_AUTH_ATTEMPTS; attempt++) {
    const res = request('POST', path, { body: { email, password: PASSWORD }, name, expected, headers: authHeaders })
    if (res.status !== 429) {
      check(res, { [`${name} succeeded`]: (r) => okStatuses.includes(r.status) })
      return res
    }
    authRateLimited.add(1)
    sleep(AUTH_INTERVAL_SECONDS * attempt * 2)
  }
  throw new Error(`${name} for ${email}: still rate limited after ${MAX_AUTH_ATTEMPTS} attempts`)
}

export function register(email) {
  const res = authRequest('/auth/register', email, 'POST /auth/register', expect.createdOrExistsOrRateLimited, [201, 409])
  if (res.status !== 201 && res.status !== 409) {
    throw new Error(`register ${email}: status ${res.status}: ${res.body}`)
  }
}

// canLogIn reports whether email logs in with LT_PASSWORD (false on 401), so setup can
// skip registering accounts that loadtest/create-users.sh already made.
export function canLogIn(email) {
  const res = authRequest('/auth/login', email, 'POST /auth/login (probe)', expect.okOrUnauthorizedOrRateLimited, [200, 401])
  return res.status === 200
}

export class Client {
  constructor(email) {
    this.email = email
    this.token = ''
    this.loggedInAt = 0
  }

  login() {
    const res = authRequest('/auth/login', this.email, 'POST /auth/login', expect.okOrRateLimited, [200])
    if (res.status !== 200) throw new Error(`login ${this.email}: status ${res.status}: ${res.body}`)
    this.token = res.json('access_token')
    this.loggedInAt = Date.now()
  }

  // auth returns a token valid for the next request, logging in again before expiry.
  auth() {
    if (!this.token || Date.now() - this.loggedInAt > TOKEN_MAX_AGE_MS) this.login()
    return this.token
  }

  get(path, name, opts = {}) {
    return request('GET', path, { ...opts, token: this.auth(), name })
  }

  post(path, body, name, opts = {}) {
    return request('POST', path, { ...opts, token: this.auth(), body, name })
  }

  // batchGet fetches several paths in parallel, as a browser loads a page's images.
  batchGet(paths, name, kind) {
    if (paths.length === 0) return []
    const token = this.auth()
    return http.batch(
      paths.map((p) => ({
        method: 'GET',
        url: BASE_URL + p,
        params: {
          headers: { Authorization: `Bearer ${token}` },
          tags: { name, kind },
          responseCallback: expect.ok,
          responseType: 'none',
        },
      })),
    )
  }

  listCourses(cursor) {
    const query = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
    return mustJSON(this.get(`/content/courses${query}`, 'GET /content/courses'), 'list courses')
  }

  coursePreview(courseId) {
    return mustJSON(this.get(`/content/courses/${courseId}`, 'GET /content/courses/{id}'), 'course preview')
  }

  enrollment(courseId) {
    return mustJSON(this.get(`/content/courses/${courseId}/enrollment`, 'GET /content/courses/{id}/enrollment'), 'enrollment status')
  }

  enroll(courseId) {
    const res = this.post(`/content/courses/${courseId}/enroll`, undefined, 'POST /content/courses/{id}/enroll', {
      expected: expect.createdOrExists,
    })
    if (res.status !== 201 && res.status !== 409) throw new Error(`enroll ${courseId}: status ${res.status}`)
  }

  courseContent(courseId) {
    return mustJSON(this.get(`/content/courses/${courseId}/content`, 'GET /content/courses/{id}/content'), 'course content')
  }

  // courseProgress returns the progress response; with allowNotEnrolled a 403 (Core has
  // not seen the enrollment event yet) is an expected answer instead of a failure.
  courseProgress(courseId, allowNotEnrolled = false) {
    return this.get(`/users/me/progress/${courseId}`, 'GET /users/me/progress/{courseId}', {
      expected: allowNotEnrolled ? expect.okOrNotEnrolledYet : expect.ok,
    })
  }

  recordProgress(lessonId, status) {
    const res = this.post('/progress', { lesson_id: lessonId, status }, 'POST /progress')
    check(res, { [`progress ${status} recorded`]: (r) => r.status === 200 })
    return res
  }
}

function mustJSON(res, what) {
  if (res.status !== 200) throw new Error(`${what}: status ${res.status}: ${res.body}`)
  return res.json()
}
