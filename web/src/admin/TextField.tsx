import { useId, type Ref } from 'react'

interface Props {
  name: string
  label: string
  value: string
  onChange(value: string): void
  error?: string
  multiline?: boolean
  rows?: number
  /** The textarea element, e.g. to read or set the cursor (multiline only). */
  textareaRef?: Ref<HTMLTextAreaElement>
}

/** A labelled input or textarea whose error is announced through aria-describedby. */
export function TextField({ name, label, value, onChange, error, multiline, rows, textareaRef }: Props) {
  const id = `${useId()}-${name}`
  const props = {
    id,
    name,
    value,
    'aria-invalid': error ? true : undefined,
    'aria-describedby': error ? `${id}-error` : undefined,
  }
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {multiline ? (
        <textarea ref={textareaRef} {...props} rows={rows ?? 4} onChange={(e) => onChange(e.target.value)} />
      ) : (
        <input {...props} type="text" onChange={(e) => onChange(e.target.value)} />
      )}
      {error && (
        <p id={`${id}-error`} className="field-error">
          {label} {error}
        </p>
      )}
    </div>
  )
}
