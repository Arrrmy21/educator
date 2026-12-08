import { useEffect, useState } from 'react'
import { getOnlineStats } from './api/stats'

export const ONLINE_POLL_MS = 60_000

/** "N students online", refreshed while the tab is visible; hidden until loaded and on errors. */
export function OnlineCount() {
  const [count, setCount] = useState<number | null>(null)

  useEffect(() => {
    let controller: AbortController | null = null
    const load = () => {
      if (document.visibilityState === 'hidden') return
      controller?.abort()
      const current = new AbortController()
      controller = current
      getOnlineStats(current.signal).then(
        (stats) => !current.signal.aborted && setCount(stats.students_online),
        () => !current.signal.aborted && setCount(null),
      )
    }
    load()
    const timer = setInterval(load, ONLINE_POLL_MS)
    // A tab coming back after a while shows a fresh number at once.
    document.addEventListener('visibilitychange', load)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', load)
      controller?.abort()
    }
  }, [])

  if (count === null) return null
  return (
    <span className="online-count" role="status">
      {count} {count === 1 ? 'student' : 'students'} online
    </span>
  )
}
