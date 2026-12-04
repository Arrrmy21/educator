import { useCallback, useEffect, useState } from 'react'
import type { Page } from './courses'

export interface PagedList<T> {
  items: T[]
  /** True while the first page is loading (including a retry of it). */
  loadingFirst: boolean
  /** True while a later page is loading. */
  loadingMore: boolean
  hasMore: boolean
  error: unknown
  loadMore(): void
  retry(): void
}

/**
 * Loads a cursor-paginated list: the first page on mount, then one page per loadMore.
 * A failed page is retried with the same cursor, so a later page is appended.
 * fetchPage must be stable (module function or useCallback).
 */
export function usePagedList<T>(fetchPage: (cursor?: string) => Promise<Page<T>>): PagedList<T> {
  const [items, setItems] = useState<T[]>([])
  const [next, setNext] = useState<string | null>(null)
  // The page being fetched: {} for the first one, { cursor } for a later one; null while idle.
  const [request, setRequest] = useState<{ cursor?: string } | null>({})
  const [error, setError] = useState<unknown>(null)
  const [failed, setFailed] = useState<{ cursor?: string } | null>(null)

  useEffect(() => {
    if (!request) return
    let active = true
    fetchPage(request.cursor).then(
      (page) => {
        if (!active) return
        setItems((prev) => (request.cursor ? [...prev, ...page.data] : page.data))
        setNext(page.next_cursor)
        setRequest(null)
      },
      (err: unknown) => {
        if (!active) return
        setError(err)
        setFailed(request)
        setRequest(null)
      },
    )
    return () => {
      active = false
    }
  }, [request, fetchPage])

  const loadMore = useCallback(() => {
    if (next) setRequest({ cursor: next })
  }, [next])
  const retry = useCallback(() => {
    setError(null)
    setRequest(failed ?? {})
  }, [failed])

  return {
    items,
    loadingFirst: request !== null && !request.cursor,
    loadingMore: request !== null && !!request.cursor,
    hasMore: next !== null,
    error,
    loadMore,
    retry,
  }
}
