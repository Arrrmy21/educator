import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import {
  createLesson,
  deleteCourse,
  deleteLesson,
  updateCourse,
  updateLesson,
  type AdminCourseDetail,
  type AdminLesson,
  type PublishStatus,
} from '../api/admin'
import { ApiError } from '../api/client'
import { LoadError, Loading } from '../pages/LoadError'
import { ConfirmButton } from './ConfirmButton'
import { CourseStats } from './CourseStats'
import { actionError, formErrors, validateCourse, validateLesson, type FieldErrors } from './forms'
import { StatusBadge } from './StatusBadge'
import { StatusField } from './StatusField'
import { TextField } from './TextField'
import { useFocusFirstError } from './useFocusFirstError'
import { useAdminCourse } from './useAdminCourse'

export function AdminCoursePage() {
  const { courseId = '' } = useParams()
  const { course, error, loading, refreshing, refresh } = useAdminCourse(courseId)
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState<string>()

  // Runs one change, then reloads the course so the page shows what the server stored.
  async function run(change: () => Promise<unknown>, failedPrefix?: string) {
    setBusy(true)
    setFailure(undefined)
    try {
      await change()
    } catch (err) {
      setFailure(failedPrefix ? `${failedPrefix} ${actionError(err)}` : actionError(err))
    } finally {
      setBusy(false)
      refresh()
    }
  }

  async function removeCourse(id: string) {
    setBusy(true)
    setFailure(undefined)
    try {
      await deleteCourse(id)
      navigate('/admin')
    } catch (err) {
      setFailure(actionError(err))
      setBusy(false)
    }
  }

  // Actions work on the lessons as shown, so they wait until a change has reloaded them.
  const locked = busy || refreshing

  if (loading) return <Loading />
  if (!course) {
    if (error instanceof ApiError && error.code === 'course_not_found') {
      return (
        <section className="page">
          <h1>Course not found</h1>
          <Link to="/admin">Back to all courses</Link>
        </section>
      )
    }
    return (
      <section className="page">
        <LoadError error={error} what="the course" onRetry={refresh} />
      </section>
    )
  }

  return (
    <section className="page">
      <p className="breadcrumb">
        <Link to="/admin">All courses</Link>
      </p>
      <h1>
        {course.title} <StatusBadge status={course.status} />
      </h1>
      {failure && (
        <p role="alert" className="form-error">
          {failure}
        </p>
      )}
      {error !== undefined && <LoadError error={error} what="the latest version of this course" onRetry={refresh} />}
      <CourseForm key={course.updated_at} course={course} onSaved={refresh} />
      <div className="actions">
        {course.status === 'published' && (
          <Link to={`/courses/${course.id}`} className="inline">
            View as a student
          </Link>
        )}
        <ConfirmButton
          label="Delete course"
          question={`Delete "${course.title}"? Students lose access to it.`}
          confirmLabel="Delete"
          disabled={locked}
          onConfirm={() => void removeCourse(course.id)}
        />
      </div>

      <h2>Statistics</h2>
      <CourseStats courseId={course.id} />

      <h2>Lessons</h2>
      <LessonList course={course} busy={locked} run={run} />
      <NewLessonForm courseId={course.id} />
    </section>
  )
}

function CourseForm({ course, onSaved }: { course: AdminCourseDetail; onSaved(): void }) {
  const [title, setTitle] = useState(course.title)
  const [description, setDescription] = useState(course.description)
  const [status, setStatus] = useState<PublishStatus>(course.status)
  const [errors, setErrors] = useState<FieldErrors>({})
  const formRef = useFocusFirstError(errors)
  const [message, setMessage] = useState<string>()
  const [saving, setSaving] = useState(false)

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setMessage(undefined)
    const found = validateCourse(title, description)
    setErrors(found)
    if (Object.keys(found).length > 0) return
    setSaving(true)
    try {
      await updateCourse(course.id, { title: title.trim(), description, status })
      onSaved()
    } catch (err) {
      const described = formErrors(err, ['title', 'description', 'status'])
      setErrors(described.fields)
      setMessage(described.message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <form ref={formRef} className="admin-form" onSubmit={handleSubmit} noValidate aria-label="Course details">
      <TextField name="title" label="Title" value={title} onChange={setTitle} error={errors.title} />
      <TextField name="description" label="Description" value={description} onChange={setDescription} error={errors.description} multiline />
      <StatusField value={status} onChange={setStatus} error={errors.status} hint="Students see a course only once it is published." />
      {message && (
        <p role="alert" className="form-error">
          {message}
        </p>
      )}
      <button type="submit" disabled={saving}>
        {saving ? 'Saving…' : 'Save course'}
      </button>
    </form>
  )
}

interface LessonListProps {
  course: AdminCourseDetail
  busy: boolean
  run(change: () => Promise<unknown>, failedPrefix?: string): Promise<void>
}

function LessonList({ course, busy, run }: LessonListProps) {
  const lessons = course.lessons
  if (lessons.length === 0) return <p className="status">No lessons yet. Add the first one below.</p>

  const save = (l: AdminLesson, changes: { sort_order?: number; status?: PublishStatus }) =>
    updateLesson(l.id, { title: l.title, content: l.content, sort_order: l.sort_order, status: l.status, ...changes })

  // Positions are stored per lesson; after a move every lesson gets its index, so ties
  // left by earlier edits are resolved too.
  function move(from: number, to: number) {
    const order = [...lessons]
    const [moved] = order.splice(from, 1)
    order.splice(to, 0, moved)
    return run(async () => {
      for (const [i, l] of order.entries()) {
        if (l.sort_order !== i) await save(l, { sort_order: i })
      }
    }, 'The new order was only partly saved; check it and move the lesson again.')
  }

  return (
    <ol className="admin-lessons" aria-label="Lessons">
      {lessons.map((l, i) => (
        <li key={l.id}>
          <div className="admin-lesson-title">
            <Link to={`/admin/courses/${course.id}/lessons/${l.id}`}>{l.title}</Link> <StatusBadge status={l.status} />
            {l.media.length > 0 && <span className="status"> · {l.media.length} media</span>}
          </div>
          <div className="actions">
            <button type="button" className="secondary inline" disabled={busy || i === 0} onClick={() => void move(i, i - 1)} aria-label={`Move "${l.title}" up`}>
              ↑
            </button>
            <button
              type="button"
              className="secondary inline"
              disabled={busy || i === lessons.length - 1}
              onClick={() => void move(i, i + 1)}
              aria-label={`Move "${l.title}" down`}
            >
              ↓
            </button>
            <button
              type="button"
              className="secondary inline"
              disabled={busy}
              onClick={() => void run(() => save(l, { status: l.status === 'published' ? 'draft' : 'published' }))}
              aria-label={`${l.status === 'published' ? 'Unpublish' : 'Publish'} "${l.title}"`}
            >
              {l.status === 'published' ? 'Unpublish' : 'Publish'}
            </button>
            <ConfirmButton
              label="Delete"
              question={`Delete "${l.title}"?`}
              confirmLabel="Delete lesson"
              disabled={busy}
              onConfirm={() => void run(() => deleteLesson(l.id))}
            />
          </div>
        </li>
      ))}
    </ol>
  )
}

function NewLessonForm({ courseId }: { courseId: string }) {
  const navigate = useNavigate()
  const [title, setTitle] = useState('')
  const [errors, setErrors] = useState<FieldErrors>({})
  const formRef = useFocusFirstError(errors)
  const [message, setMessage] = useState<string>()
  const [saving, setSaving] = useState(false)

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setMessage(undefined)
    const found = validateLesson(title, '')
    setErrors(found)
    if (Object.keys(found).length > 0) return
    setSaving(true)
    try {
      const lesson = await createLesson(courseId, { title: title.trim(), content: '' })
      navigate(`/admin/courses/${courseId}/lessons/${lesson.id}`)
    } catch (err) {
      const described = formErrors(err, ['title'])
      setErrors(described.fields)
      setMessage(described.message)
      setSaving(false)
    }
  }

  return (
    <form ref={formRef} className="admin-form" onSubmit={handleSubmit} noValidate aria-label="New lesson">
      <h3>New lesson</h3>
      <TextField name="title" label="Lesson title" value={title} onChange={setTitle} error={errors.title} />
      {message && (
        <p role="alert" className="form-error">
          {message}
        </p>
      )}
      <button type="submit" disabled={saving}>
        {saving ? 'Adding…' : 'Add draft lesson'}
      </button>
    </form>
  )
}
