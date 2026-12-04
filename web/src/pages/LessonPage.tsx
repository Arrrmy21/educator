import { useCallback, useEffect, useRef } from 'react'
import { Link, NavLink, useParams } from 'react-router'
import { ApiError } from '../api/client'
import { getCourseContent } from '../api/courses'
import { useApi } from '../api/useApi'
import { LessonContent } from '../lessons/LessonContent'
import { LoadError, Loading } from './LoadError'

export function LessonPage() {
  const { courseId = '', lessonId = '' } = useParams()
  const loadContent = useCallback(() => getCourseContent(courseId), [courseId])
  const [result, reload] = useApi(loadContent)
  const titleRef = useRef<HTMLHeadingElement>(null)
  const shownLesson = useRef(lessonId)
  const ready = result.state === 'ready'

  // Lesson links only change :lessonId, so the page stays mounted: start the new lesson
  // at the top and move focus to its title, so screen readers announce it.
  useEffect(() => {
    if (!ready || shownLesson.current === lessonId) return
    shownLesson.current = lessonId
    window.scrollTo(0, 0)
    titleRef.current?.focus()
  }, [ready, lessonId])

  if (result.state === 'loading') return <Loading />
  if (result.state === 'error') {
    const err = result.error
    if (err instanceof ApiError && err.code === 'not_enrolled') {
      return (
        <section className="page">
          <h1>Enroll to read this course</h1>
          <p>
            Lessons are open to enrolled students. <Link to={`/courses/${courseId}`}>Go to the course page to enroll</Link>
          </p>
        </section>
      )
    }
    if (err instanceof ApiError && err.status === 404) {
      return (
        <section className="page">
          <h1>Course not found</h1>
          <p>
            <Link to="/">Back to all courses</Link>
          </p>
        </section>
      )
    }
    return (
      <section className="page">
        <LoadError error={err} what="this lesson" onRetry={reload} />
      </section>
    )
  }

  const course = result.data
  const lessons = [...course.lessons].sort((a, b) => a.sort_order - b.sort_order)
  const index = lessons.findIndex((l) => l.id === lessonId)
  const lesson = lessons[index]
  const prev = lessons[index - 1]
  const next = lessons[index + 1]

  return (
    <div className="lesson-layout">
      <nav className="lesson-nav" aria-label="Lessons">
        <Link to={`/courses/${course.id}`} className="course-title">
          {course.title}
        </Link>
        <ol>
          {lessons.map((l) => (
            <li key={l.id}>
              <NavLink to={`/courses/${course.id}/lessons/${l.id}`}>{l.title}</NavLink>
            </li>
          ))}
        </ol>
      </nav>
      <article className="page lesson">
        {lesson ? (
          <>
            <h1 ref={titleRef} tabIndex={-1}>
              {lesson.title}
            </h1>
            <LessonContent content={lesson.content} />
            {(prev || next) && (
              <nav className="pager" aria-label="Lesson pages">
                {prev ? <Link to={`/courses/${course.id}/lessons/${prev.id}`}>← {prev.title}</Link> : <span />}
                {next && <Link to={`/courses/${course.id}/lessons/${next.id}`}>{next.title} →</Link>}
              </nav>
            )}
          </>
        ) : (
          <>
            <h1>Lesson not found</h1>
            <p className="status">It may have been removed. Pick a lesson from the list.</p>
          </>
        )}
      </article>
    </div>
  )
}
