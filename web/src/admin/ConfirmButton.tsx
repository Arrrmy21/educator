import { useEffect, useRef, useState } from 'react'

interface Props {
  label: string
  /** The trigger's accessible name, when several triggers share the visible label. */
  ariaLabel?: string
  question: string
  confirmLabel: string
  disabled?: boolean
  onConfirm(): void
}

/** A destructive action that asks inline before it runs; no browser dialog. */
export function ConfirmButton({ label, ariaLabel, question, confirmLabel, disabled, onConfirm }: Props) {
  const [asking, setAsking] = useState(false)
  // Focus follows the swap between the trigger and the question, so keyboard and
  // screen-reader users land on the choice instead of the top of the page.
  const cancelRef = useRef<HTMLButtonElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const opened = useRef(false)

  useEffect(() => {
    if (asking) cancelRef.current?.focus()
    else if (opened.current) triggerRef.current?.focus()
    opened.current = asking
  }, [asking])

  if (!asking) {
    return (
      <button
        ref={triggerRef}
        type="button"
        className="danger inline"
        aria-label={ariaLabel}
        disabled={disabled}
        onClick={() => setAsking(true)}
      >
        {label}
      </button>
    )
  }
  return (
    <span className="confirm" role="group" aria-label={question}>
      <span>{question}</span>
      <button
        type="button"
        className="danger inline"
        disabled={disabled}
        onClick={() => {
          setAsking(false)
          onConfirm()
        }}
      >
        {confirmLabel}
      </button>
      <button ref={cancelRef} type="button" className="secondary inline" onClick={() => setAsking(false)}>
        Cancel
      </button>
    </span>
  )
}
