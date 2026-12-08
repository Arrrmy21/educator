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

export const EMAIL_DOMAIN = 'loadtest.local'

export function emailFor(index) {
  return `loadtest-${String(index).padStart(3, '0')}@${EMAIL_DOMAIN}`
}

// The gateway allows 5 auth requests per second per IP (burst 10), and every VU
// shares the IP of the k6 container: one auth request per 250 ms stays under it.
export const AUTH_INTERVAL_SECONDS = 0.25
