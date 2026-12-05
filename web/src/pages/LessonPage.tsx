import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, NavLink, useParams } from 'react-router'
import { ApiError } from '../api/client'
import { getCourseContent, type LessonMedia } from '../api/courses'
import { describeError } from '../api/errors'
import { getCourseProgress, recordProgress } from '../api/progress'
import { useApi } from '../api/useApi'
import { LessonContent } from '../lessons/LessonContent'
import { MediaThumbnail } from '../lessons/MediaThumbnail'
import { VideoPlayer } from '../lessons/VideoPlayer'
import { LoadError, Loading } from './LoadError'

export function LessonPage() {
  const { courseId = '', lessonId = '' } = useParams()
  const loadContent = useCallback(() => getCourseContent(courseId), [courseId])
  const [result, reload] = useApi(loadContent)
  const loadProgress = useCallback(() => getCourseProgress(courseId), [courseId])
  // Optional: without it (Core lagging behind the enrollment, or down) lessons simply
  // show no ticks, and marking still works.
  const [progress] = useApi(loadProgress)
  const [markedDone, setMarkedDone] = useState<ReadonlySet<string>>(new Set())
  const completed = new Set(markedDone)
  if (progress.state === 'ready') {
    for (const l of progress.data.lessons) if (l.status === 'completed') completed.add(l.lesson_id)
  }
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
              <NavLink to={`/courses/${course.id}/lessons/${l.id}`}>
                <LessonThumbnail media={l.media} />
                {l.title}
                {completed.has(l.id) && (
                  <>
                    <span className="done-mark" aria-hidden="true">
                      {' '}
                      ✓
                    </span>
                    {' '}
                    <span className="visually-hidden">(completed)</span>
                  </>
                )}
              </NavLink>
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
            {videos(lesson.media).map((m, i, all) => (
              <VideoPlayer
                key={m.id}
                courseId={course.id}
                media={m}
                label={all.length > 1 ? `${lesson.title}, video ${i + 1}` : `${lesson.title} video`}
              />
            ))}
            <LessonContent content={lesson.content} />
            <CompleteLesson
              key={lesson.id}
              lessonId={lesson.id}
              done={completed.has(lesson.id)}
              onDone={() => setMarkedDone((prev) => new Set(prev).add(lesson.id))}
            />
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

/** A lesson's videos, in the order the admin set; images appear in the text instead. */
function videos(media: LessonMedia[]): LessonMedia[] {
  return media.filter((m) => m.type === 'video')
}

/** The lesson's first ready video, as a thumbnail in the lesson list. */
function LessonThumbnail({ media }: { media: LessonMedia[] }) {
  const video = videos(media).find((m) => m.status === 'ready')
  return video ? <MediaThumbnail mediaId={video.id} /> : null
}

function CompleteLesson({ lessonId, done, onDone }: { lessonId: string; done: boolean; onDone: () => void }) {
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const statusRef = useRef<HTMLParagraphElement>(null)
  const justMarked = useRef(false)

  // The button disappears on success; keep keyboard and screen-reader users in place.
  useEffect(() => {
    if (done && justMarked.current) statusRef.current?.focus()
  }, [done])

  async function markCompleted() {
    setSaving(true)
    setError(null)
    try {
      await recordProgress(lessonId, 'completed')
      justMarked.current = true
      onDone()
    } catch (err) {
      // Core learns of enrollments and lessons from events, so right after enrolling or
      // publishing it may not know them for a moment.
      if (err instanceof ApiError && (err.code === 'not_enrolled' || err.code === 'lesson_not_found')) {
        setError("Your progress can't be saved yet. Try again in a moment.")
      } else {
        setError(`Couldn't save your progress. ${describeError(err).message ?? ''}`.trim())
      }
    } finally {
      setSaving(false)
    }
  }

  if (done) {
    return (
      <p className="lesson-done" role="status" ref={statusRef} tabIndex={-1}>
        <span className="badge">Completed</span>
      </p>
    )
  }
  return (
    <div className="lesson-done">
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      <button type="button" className="inline" disabled={saving} onClick={() => void markCompleted()}>
        {saving ? 'Saving…' : 'Mark as completed'}
      </button>
    </div>
  )
}
