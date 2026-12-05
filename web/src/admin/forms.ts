// Client-side checks mirror Content's rules (pkg/validation.Text) so most mistakes are
// caught before a request; the server stays authoritative and its validation_failed
// field messages are shown the same way.
import { ApiError } from '../api/client'
import { describeError } from '../api/errors'

export type FieldErrors = Record<string, string>

const MAX_TITLE = 200
const MAX_DESCRIPTION = 5000
const MAX_CONTENT = 100_000

function text(errors: FieldErrors, name: string, value: string, required: boolean, max: number) {
  if (value === '') {
    if (required) errors[name] = 'is required'
  } else if ([...value].length > max) {
    errors[name] = `must be at most ${max} characters`
  }
}

export function validateCourse(title: string, description: string): FieldErrors {
  const errors: FieldErrors = {}
  text(errors, 'title', title.trim(), true, MAX_TITLE)
  text(errors, 'description', description, false, MAX_DESCRIPTION)
  return errors
}

export function validateLesson(title: string, content: string): FieldErrors {
  const errors: FieldErrors = {}
  text(errors, 'title', title.trim(), true, MAX_TITLE)
  text(errors, 'content', content, false, MAX_CONTENT)
  return errors
}

/**
 * What a form shows for a failed request: the API's messages for the form's own fields,
 * otherwise one message for the whole form.
 */
export function formErrors(err: unknown, fields: readonly string[]): { fields: FieldErrors; message?: string } {
  if (err instanceof ApiError && err.code === 'validation_failed') {
    const known: FieldErrors = {}
    for (const f of fields) if (err.fields[f]) known[f] = err.fields[f]
    if (Object.keys(known).length > 0) return { fields: known }
  }
  return { fields: {}, message: actionError(err) }
}

/** A sentence for a failed admin action. */
export function actionError(err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'course_not_found':
        return 'This course no longer exists.'
      case 'lesson_not_found':
        return 'This lesson no longer exists.'
      case 'forbidden':
        return 'Your account is not an admin account.'
    }
  }
  return describeError(err).message ?? 'Something went wrong. Try again.'
}
