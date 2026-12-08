import { useEffect, useRef, useState } from 'react'
import { listCourseStats, type CourseStatsSummary } from '../api/admin'

const MAX_IDS = 100

/**
 * Loads the statistics of the courses shown, once per course: "Load more" asks only for
 * the new ones. A failed request is retried the next time the list changes; until then
 * those courses show no figures, since the list is usable without them.
 */
export function useStatsSummaries(ids: string[]): ReadonlyMap<string, CourseStatsSummary> {
  const [summaries, setSummaries] = useState<ReadonlyMap<string, CourseStatsSummary>>(new Map())
  const requested = useRef(new Set<string>())
  const key = ids.join(',')

  useEffect(() => {
    const missing = (key ? key.split(',') : []).filter((id) => !requested.current.has(id))
    for (let i = 0; i < missing.length; i += MAX_IDS) {
      const chunk = missing.slice(i, i + MAX_IDS)
      chunk.forEach((id) => requested.current.add(id))
      listCourseStats(chunk).then(
        (res) =>
          setSummaries((prev) => {
            const next = new Map(prev)
            res.data.forEach((s) => next.set(s.course_id, s))
            return next
          }),
        () => chunk.forEach((id) => requested.current.delete(id)),
      )
    }
  }, [key])

  return summaries
}
