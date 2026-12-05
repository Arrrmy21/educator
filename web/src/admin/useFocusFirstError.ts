import { useEffect, useRef } from 'react'
import type { FieldErrors } from './forms'

/**
 * Moves focus to the first invalid field each time a submit reports field errors, so
 * screen readers read its message (linked through aria-describedby).
 */
export function useFocusFirstError(errors: FieldErrors) {
  const formRef = useRef<HTMLFormElement>(null)
  useEffect(() => {
    if (Object.keys(errors).length === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [errors])
  return formRef
}
