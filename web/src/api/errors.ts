import type { FieldErrors } from '../auth/validation'
import { ApiError } from './client'

export interface ErrorDescription {
  message?: string
  fields: FieldErrors
}

/** Turns a failed request into what a form shows: per-field messages and/or one form message. */
export function describeError(err: unknown): ErrorDescription {
  if (!(err instanceof ApiError)) {
    // fetch rejects with a TypeError when the request never got a response.
    return { message: "Can't reach the server. Check your connection and try again.", fields: {} }
  }
  switch (err.code) {
    case 'validation_failed': {
      const fields: FieldErrors = {}
      if (err.fields.email) fields.email = err.fields.email
      if (err.fields.password) fields.password = err.fields.password
      return Object.keys(fields).length > 0 ? { fields } : { message: err.message, fields }
    }
    case 'email_taken':
      return { fields: { email: 'is already registered' } }
    case 'invalid_credentials':
      return { message: 'Wrong email or password.', fields: {} }
  }
  if (err.status === 429) return { message: 'Too many attempts. Wait a few seconds and try again.', fields: {} }
  if (err.status === 502 || err.status === 503 || err.status === 504) {
    return { message: 'The service is temporarily unavailable. Try again in a moment.', fields: {} }
  }
  return { message: 'Something went wrong. Try again.', fields: {} }
}
