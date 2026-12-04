// Client-side checks mirror Core's rules so most mistakes are caught before a request;
// the server stays authoritative. Messages are fragments shown after the field label,
// the same form the API uses in validation_failed responses ("is required").

const MAX_EMAIL_BYTES = 254
const MIN_PASSWORD_CHARS = 8
const MAX_PASSWORD_BYTES = 72 // bcrypt limit

export type Field = 'email' | 'password'
export type FieldErrors = Partial<Record<Field, string>>

const byteLength = (s: string) => new TextEncoder().encode(s).length

function emailError(email: string): string | undefined {
  const trimmed = email.trim()
  if (trimmed === '') return 'is required'
  if (byteLength(trimmed) > MAX_EMAIL_BYTES) return `must be at most ${MAX_EMAIL_BYTES} bytes`
  if (!/^[^\s@]+@[^\s@]+$/.test(trimmed)) return 'must be a valid email address'
  return undefined
}

export function validateRegistration(email: string, password: string): FieldErrors {
  const errors: FieldErrors = {}
  const e = emailError(email)
  if (e) errors.email = e
  if (password === '') errors.password = 'is required'
  else if ([...password].length < MIN_PASSWORD_CHARS) errors.password = `must be at least ${MIN_PASSWORD_CHARS} characters`
  else if (byteLength(password) > MAX_PASSWORD_BYTES) errors.password = `must be at most ${MAX_PASSWORD_BYTES} bytes`
  return errors
}

export function validateLogin(email: string, password: string): FieldErrors {
  const errors: FieldErrors = {}
  if (email.trim() === '') errors.email = 'is required'
  if (password === '') errors.password = 'is required'
  return errors
}
