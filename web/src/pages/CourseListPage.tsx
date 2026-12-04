import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router'
import { listCourses, type CourseSummary } from '../api/courses'
import { LoadError, Loading } from './LoadError'

export function CourseListPage() {
  const [courses, setCourses] = useState<CourseSummary[]>([])
  const [next, setNext] = useState<string | null>(null)
  // The page being fetched: {} for the first one, { cursor } for the one after it;
  // null while idle.
  const [request, setRequest] = useState<{ cursor?: string } | null>({})
  const [error, setError] = useState<unknown>(null)
  const [failed, setFailed] = useState<{ cursor?: string } | null>(null)

  useEffect(() => {
    if (!request) return
    let active = true
    listCourses(request.cursor).then(
      (page) => {
        if (!active) return
        setCourses((prev) => (request.cursor ? [...prev, ...page.data] : page.data))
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
  }, [request])

  const loadMore = useCallback(() => next && setRequest({ cursor: next }), [next])
  const retry = useCallback(() => {
    setError(null)
    setRequest(failed ?? {})
  }, [failed])
  const firstLoad = request !== null && !request.cursor

  return (
    <section className="page">
      <h1>Courses</h1>
      {firstLoad && <Loading />}
      {!firstLoad && courses.length === 0 && !error && <p className="status">No courses are published yet.</p>}
      {courses.length > 0 && (
        <ul className="course-list">
          {courses.map((c) => (
            <li key={c.id}>
              <Link to={`/courses/${c.id}`} className="course-link">
                <strong>{c.title}</strong>
                {c.description && <span>{c.description}</span>}
              </Link>
            </li>
          ))}
        </ul>
      )}
      {error !== null && <LoadError error={error} what="courses" onRetry={retry} />}
      {next && !error && (
        <button type="button" className="secondary" disabled={request !== null} onClick={loadMore}>
          {request?.cursor ? 'Loading…' : 'Load more'}
        </button>
      )}
    </section>
  )
}
