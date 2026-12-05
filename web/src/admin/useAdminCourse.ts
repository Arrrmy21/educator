import { useCallback, useEffect, useState } from 'react'
import { getAdminCourse, type AdminCourseDetail } from '../api/admin'

interface Loaded {
  id: string
  attempt: number
  course?: AdminCourseDetail
  error?: unknown
}

export interface AdminCourseState {
  /** The course as last loaded; kept while a refresh runs or after a refresh fails. */
  course?: AdminCourseDetail
  error?: unknown
  /** True until the first response for this course. */
  loading: boolean
  /** True while a refresh runs: the course shown may be out of date. */
  refreshing: boolean
  /** Loads the course again without hiding the current one, e.g. after a change. */
  refresh(): void
}

export function useAdminCourse(courseId: string): AdminCourseState {
  const [attempt, setAttempt] = useState(0)
  const [loaded, setLoaded] = useState<Loaded | null>(null)

  useEffect(() => {
    let active = true
    getAdminCourse(courseId).then(
      (course) => active && setLoaded({ id: courseId, attempt, course }),
      (error: unknown) =>
        active && setLoaded((prev) => ({ id: courseId, attempt, course: prev?.id === courseId ? prev.course : undefined, error })),
    )
    return () => {
      active = false
    }
  }, [courseId, attempt])

  const refresh = useCallback(() => setAttempt((n) => n + 1), [])
  const current = loaded?.id === courseId ? loaded : null
  return {
    course: current?.course,
    error: current?.error,
    loading: current === null,
    refreshing: current !== null && current.attempt !== attempt,
    refresh,
  }
}
