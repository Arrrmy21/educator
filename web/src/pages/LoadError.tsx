import { describeError } from '../api/errors'
import type { PagedList } from '../api/usePagedList'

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

/** The "Load more" button of a paged list; hidden on the last page and while an error shows. */
export function LoadMore({ list }: { list: Pick<PagedList<unknown>, 'hasMore' | 'error' | 'loadingMore' | 'loadMore'> }) {
  if (!list.hasMore || list.error !== null) return null
  return (
    <button type="button" className="secondary" disabled={list.loadingMore} onClick={list.loadMore}>
      {list.loadingMore ? 'Loading…' : 'Load more'}
    </button>
  )
}
