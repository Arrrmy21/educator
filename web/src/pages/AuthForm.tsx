import { useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { describeError } from '../api/errors'
import type { Field, FieldErrors } from '../auth/validation'

interface Props {
  title: string
  submitLabel: string
  passwordAutoComplete: 'current-password' | 'new-password'
  notice?: string
  validate(email: string, password: string): FieldErrors
  submit(email: string, password: string): Promise<void>
  footer: ReactNode
}

const labels: Record<Field, string> = { email: 'Email', password: 'Password' }

export function AuthForm({ title, submitLabel, passwordAutoComplete, notice, validate, submit, footer }: Props) {
  const id = useId()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const inputs = useRef<Partial<Record<Field, HTMLInputElement | null>>>({})

  // Focus lands on the first invalid field, so screen readers read its error
  // (linked through aria-describedby).
  function focusFirstError(errors: FieldErrors) {
    const first = (['email', 'password'] as const).find((f) => errors[f])
    if (first) inputs.current[first]?.focus()
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setFormError(null)
    const errors = validate(email, password)
    setFieldErrors(errors)
    if (Object.keys(errors).length > 0) {
      focusFirstError(errors)
      return
    }

    setSubmitting(true)
    try {
      await submit(email, password)
    } catch (err) {
      const described = describeError(err)
      setFieldErrors(described.fields)
      setFormError(described.message ?? null)
      setSubmitting(false)
      focusFirstError(described.fields)
    }
    // On success the page navigates away, so there is nothing to reset.
  }

  function input(field: Field, type: string, value: string, onChange: (v: string) => void, autoComplete: string) {
    const inputId = `${id}-${field}`
    const error = fieldErrors[field]
    return (
      <div className="field">
        <label htmlFor={inputId}>{labels[field]}</label>
        <input
          id={inputId}
          ref={(el) => {
            inputs.current[field] = el
          }}
          type={type}
          value={value}
          autoComplete={autoComplete}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? `${inputId}-error` : undefined}
          onChange={(e) => onChange(e.target.value)}
        />
        {error && (
          <p id={`${inputId}-error`} className="field-error">
            {labels[field]} {error}
          </p>
        )}
      </div>
    )
  }

  return (
    <section className="card">
      <h1>{title}</h1>
      {notice && <p className="notice">{notice}</p>}
      <form onSubmit={handleSubmit} noValidate>
        {input('email', 'email', email, setEmail, 'email')}
        {input('password', 'password', password, setPassword, passwordAutoComplete)}
        {formError && (
          <p role="alert" className="form-error">
            {formError}
          </p>
        )}
        <button type="submit" disabled={submitting}>
          {submitting ? 'Please wait…' : submitLabel}
        </button>
      </form>
      <p className="form-footer">{footer}</p>
    </section>
  )
}
