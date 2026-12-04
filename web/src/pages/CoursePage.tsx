import { useCallback, useState } from 'react'
import { Link, useParams } from 'react-router'
import { ApiError } from '../api/client'
import { enroll, getCourse, getEnrollment } from '../api/courses'
import { describeError } from '../api/errors'
import { useApi } from '../api/useApi'
import { LoadError, Loading } from './LoadError'

/** Remounts per course, so enrollment state never carries over from another course. */
export function CoursePage() {
  const { courseId = '' } = useParams()
  return <CourseDetails key={courseId} courseId={courseId} />
}

function CourseDetails({ courseId }: { courseId: string }) {
  const loadCourse = useCallback(() => Promise.all([getCourse(courseId), getEnrollment(courseId)]), [courseId])
  const [result, reload] = useApi(loadCourse)
  const [enrolling, setEnrolling] = useState(false)
  const [enrollError, setEnrollError] = useState<string | null>(null)
  const [justEnrolled, setJustEnrolled] = useState(false)

  async function handleEnroll() {
    setEnrolling(true)
    setEnrollError(null)
    try {
      await enroll(courseId)
      setJustEnrolled(true)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'already_enrolled') setJustEnrolled(true)
      else setEnrollError(`Couldn't enroll. ${describeError(err).message ?? ''}`.trim())
    } finally {
      setEnrolling(false)
    }
  }

  if (result.state === 'loading') return <Loading />
  if (result.state === 'error') {
    if (result.error instanceof ApiError && result.error.status === 404) {
      return (
        <section className="page">
          <h1>Course not found</h1>
          <p>
            It may have been unpublished or removed. <Link to="/">Back to all courses</Link>
          </p>
        </section>
      )
    }
    return (
      <section className="page">
        <LoadError error={result.error} what="this course" onRetry={reload} />
      </section>
    )
  }

  const [course, enrollment] = result.data
  const enrolled = enrollment.enrolled || justEnrolled
  const lessons = [...course.lessons].sort((a, b) => a.sort_order - b.sort_order)
  const firstLesson = lessons[0]

  return (
    <section className="page">
      <p>
        <Link to="/">← All courses</Link>
      </p>
      <h1>{course.title}</h1>
      {course.description && <p className="lead">{course.description}</p>}
      {enrollError && (
        <p role="alert" className="form-error">
          {enrollError}
        </p>
      )}
      {enrolled ? (
        <p className="enrolled">
          <span className="badge">Enrolled</span>
          {firstLesson && <Link to={`/courses/${course.id}/lessons/${firstLesson.id}`}>Start learning</Link>}
        </p>
      ) : (
        <button type="button" className="inline" disabled={enrolling} onClick={() => void handleEnroll()}>
          {enrolling ? 'Enrolling…' : 'Enroll'}
        </button>
      )}
      <h2>
        {course.lesson_count} {course.lesson_count === 1 ? 'lesson' : 'lessons'}
      </h2>
      {lessons.length === 0 ? (
        <p className="status">No lessons are published yet.</p>
      ) : (
        <ol className="lesson-list">
          {lessons.map((l) => (
            <li key={l.id}>{enrolled ? <Link to={`/courses/${course.id}/lessons/${l.id}`}>{l.title}</Link> : l.title}</li>
          ))}
        </ol>
      )}
    </section>
  )
}
