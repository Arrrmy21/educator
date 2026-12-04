import { describeError } from '../api/errors'

/** The error state of a page or section: what went wrong, and a way to try again. */
export function LoadError({ error, what, onRetry }: { error: unknown; what: string; onRetry: () => void }) {
  return (
    <div role="alert" className="load-error">
      <p className="form-error">
        Couldn't load {what}. {describeError(error).message}
      </p>
      <button type="button" className="secondary inline" onClick={onRetry}>
        Try again
      </button>
    </div>
  )
}

export function Loading() {
  return (
    <p role="status" className="status">
      Loading…
    </p>
  )
}
