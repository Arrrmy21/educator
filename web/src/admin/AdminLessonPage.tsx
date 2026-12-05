import { useDeferredValue, useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router'
import { updateLesson, type AdminLesson, type PublishStatus } from '../api/admin'
import { ApiError } from '../api/client'
import { LessonContent } from '../lessons/LessonContent'
import { LoadError, Loading } from '../pages/LoadError'
import { formErrors, validateLesson, type FieldErrors } from './forms'
import { StatusBadge } from './StatusBadge'
import { StatusField } from './StatusField'
import { TextField } from './TextField'
import { useFocusFirstError } from './useFocusFirstError'
import { useAdminCourse } from './useAdminCourse'

export function AdminLessonPage() {
  const { courseId = '', lessonId = '' } = useParams()
  const { course, error, loading, refresh } = useAdminCourse(courseId)

  if (loading) return <Loading />
  const lesson = course?.lessons.find((l) => l.id === lessonId)
  if (!course || !lesson) {
    const missing = course || (error instanceof ApiError && error.code === 'course_not_found')
    return (
      <section className="page">
        {missing ? <h1>Lesson not found</h1> : <LoadError error={error} what="the lesson" onRetry={refresh} />}
        <Link to={course ? `/admin/courses/${course.id}` : '/admin'}>Back</Link>
      </section>
    )
  }

  return (
    <section className="page wide">
      <p className="breadcrumb">
        <Link to="/admin">All courses</Link> / <Link to={`/admin/courses/${course.id}`}>{course.title}</Link>
      </p>
      {error !== undefined && <LoadError error={error} what="the latest version of this lesson" onRetry={refresh} />}
      <LessonEditor key={lesson.id} lesson={lesson} onSaved={refresh} />
      {lesson.media.length > 0 && (
        <>
          <h2>Attached media</h2>
          <ul className="admin-media">
            {lesson.media.map((m) => (
              <li key={m.id}>
                <code>{m.id}</code> {m.type ?? 'unknown type'} · {m.status}
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  )
}

function LessonEditor({ lesson, onSaved }: { lesson: AdminLesson; onSaved(): void }) {
  const [title, setTitle] = useState(lesson.title)
  const [content, setContent] = useState(lesson.content)
  // The preview may lag behind fast typing instead of slowing the textarea down.
  const previewContent = useDeferredValue(content)
  const [status, setStatus] = useState<PublishStatus>(lesson.status)
  const [errors, setErrors] = useState<FieldErrors>({})
  const formRef = useFocusFirstError(errors)
  const [message, setMessage] = useState<string>()
  const [saved, setSaved] = useState(false)
  const [saving, setSaving] = useState(false)

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setMessage(undefined)
    setSaved(false)
    const found = validateLesson(title, content)
    setErrors(found)
    if (Object.keys(found).length > 0) return
    setSaving(true)
    try {
      // The position is changed from the course page; keep the stored one.
      await updateLesson(lesson.id, { title: title.trim(), content, sort_order: lesson.sort_order, status })
      setSaved(true)
      onSaved()
    } catch (err) {
      const described = formErrors(err, ['title', 'content', 'status'])
      setErrors(described.fields)
      setMessage(described.message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <h1>
        {lesson.title} <StatusBadge status={lesson.status} />
      </h1>
      <div className="editor">
        <form ref={formRef} className="admin-form" onSubmit={handleSubmit} noValidate aria-label="Lesson">
          <TextField name="title" label="Title" value={title} onChange={setTitle} error={errors.title} />
          <TextField name="content" label="Content" value={content} onChange={setContent} error={errors.content} multiline rows={18} />
          <p className="hint">
            Blank lines separate blocks. <code># Heading</code>, <code>## Subheading</code>, <code>![alt text](/path)</code> on its own
            line for an image; anything else is a paragraph.
          </p>
          <StatusField value={status} onChange={setStatus} error={errors.status} hint="Students see a lesson only once it is published." />
          {message && (
            <p role="alert" className="form-error">
              {message}
            </p>
          )}
          {saved && (
            <p role="status" className="notice">
              Saved.
            </p>
          )}
          <button type="submit" disabled={saving}>
            {saving ? 'Saving…' : 'Save lesson'}
          </button>
        </form>
        <section className="preview" aria-label="Preview">
          <h2 className="preview-label">Preview</h2>
          <h1>{title.trim() || 'Untitled lesson'}</h1>
          <LessonContent content={previewContent} />
        </section>
      </div>
    </>
  )
}
