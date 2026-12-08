// Run settings, all from environment variables (k6 -e NAME=value or docker -e).

function num(name, def) {
  const raw = __ENV[name]
  if (raw === undefined || raw === '') return def
  const v = Number(raw)
  if (!Number.isFinite(v) || v <= 0) throw new Error(`${name} must be a positive number, got "${raw}"`)
  return v
}

export const BASE_URL = (__ENV.BASE_URL || 'http://gateway/api/v1').replace(/\/+$/, '')
// Required; checked in setup() so `k6 inspect` works without it.
export const PASSWORD = __ENV.LT_PASSWORD || ''
export const USERS = Math.floor(num('USERS', 5))
export const LESSONS = Math.floor(num('LESSONS', 4))
// Divides every wait (reading, playback), so SPEED=20 runs a session 20 times faster.
export const SPEED = num('SPEED', 1)
export const READ_WPM = num('READ_WPM', 200)
// Upper bound of the reading pause per lesson (text and images); videos still play in full.
export const MAX_READ_SECONDS = num('MAX_READ_SECONDS', 30)
export const BUFFER_SECONDS = num('BUFFER_SECONDS', 30)
export const MAX_DURATION = __ENV.MAX_DURATION || '2h'
// Sent as X-Loadtest-Key on login and registration: with the gateway's LOADTEST_KEY it
// skips the auth rate limit, so LOGIN_RATE can go above 4.
export const LOADTEST_KEY = __ENV.LOADTEST_KEY || ''
// Students starting (logging in) per second.
export const LOGIN_RATE = num('LOGIN_RATE', 4)
// SLICE=i/n runs the i-th of n equal parts of the students (1-based), for one k6 per
// machine; every part uses the same USERS and the same accounts as an unsplit run.
export const SLICE = parseSlice(__ENV.SLICE || '')

function parseSlice(raw) {
  if (!raw) return null
  const m = /^(\d+)\/(\d+)$/.exec(raw)
  const i = m ? Number(m[1]) : 0
  const n = m ? Number(m[2]) : 0
  if (!m || n < 1 || i < 1 || i > n) throw new Error(`SLICE must look like 2/4 (part 2 of 4), got "${raw}"`)
  const bounds = Array.from({ length: n + 1 }, (_, k) => (k === 0 ? '0' : k === n ? '1' : `${k}/${n}`))
  return { index: i, count: n, segment: `${bounds[i - 1]}:${bounds[i]}`, sequence: bounds.join(',') }
}

export const EMAIL_DOMAIN = 'loadtest.local'

export function emailFor(index) {
  return `loadtest-${String(index).padStart(3, '0')}@${EMAIL_DOMAIN}`
}

// The gateway allows 5 auth requests per second per IP (burst 10), and every VU
// shares the IP of the k6 container: one auth request per 250 ms (LOGIN_RATE 4) stays
// under it. Above that, LOADTEST_KEY is required.
export const MAX_LOGIN_RATE_WITHOUT_KEY = 4
export const AUTH_INTERVAL_SECONDS = 1 / LOGIN_RATE
