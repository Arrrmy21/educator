import { useCallback, useEffect, useState } from 'react'

export type Loadable<T> =
  | { state: 'loading' }
  | { state: 'error'; error: unknown }
  | { state: 'ready'; data: T }

interface Settled<T> {
  load: () => Promise<T>
  attempt: number
  result: Loadable<T>
}

/**
 * Runs load when the component mounts and whenever load changes (wrap it in
 * useCallback), and ignores results that arrive after a newer request or an unmount.
 * reload runs it again, e.g. from a "Try again" button.
 */
export function useApi<T>(load: () => Promise<T>): [Loadable<T>, () => void] {
  const [attempt, setAttempt] = useState(0)
  const [settled, setSettled] = useState<Settled<T> | null>(null)

  useEffect(() => {
    let active = true
    load().then(
      (data) => active && setSettled({ load, attempt, result: { state: 'ready', data } }),
      (error: unknown) => active && setSettled({ load, attempt, result: { state: 'error', error } }),
    )
    return () => {
      active = false
    }
  }, [load, attempt])

  const reload = useCallback(() => setAttempt((n) => n + 1), [])
  // A result belongs to the request that produced it; a newer request shows as loading.
  const current = settled && settled.load === load && settled.attempt === attempt ? settled.result : { state: 'loading' as const }
  return [current, reload]
}
