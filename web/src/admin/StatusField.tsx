import { useId } from 'react'
import type { PublishStatus } from '../api/admin'

interface Props {
  value: PublishStatus
  onChange(value: PublishStatus): void
  error?: string
  hint: string
}

export function StatusField({ value, onChange, error, hint }: Props) {
  const id = useId()
  return (
    <div className="field">
      <label htmlFor={id}>Status</label>
      <select
        id={id}
        value={value}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `${id}-hint ${id}-error` : `${id}-hint`}
        onChange={(e) => onChange(e.target.value === 'published' ? 'published' : 'draft')}
      >
        <option value="draft">Draft</option>
        <option value="published">Published</option>
      </select>
      <p id={`${id}-hint`} className="hint">
        {hint}
      </p>
      {error && (
        <p id={`${id}-error`} className="field-error">
          Status {error}
        </p>
      )}
    </div>
  )
}
