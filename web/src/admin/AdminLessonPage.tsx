import { useDeferredValue, useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router'
import { updateLesson, type AdminLesson, type PublishStatus } from '../api/admin'
import { API_BASE, ApiError } from '../api/client'
import { LessonContent } from '../lessons/LessonContent'
import { LoadError, Loading } from '../pages/LoadError'
import { formErrors, validateLesson, type FieldErrors } from './forms'
import { LessonMediaPanel } from './LessonMediaPanel'
import { StatusBadge } from './StatusBadge'
import { StatusField } from './StatusField'
import { TextField } from './TextField'
import { useFocusFirstError } from './useFocusFirstError'
import { useAdminCourse } from './useAdminCourse'

export function AdminLessonPage() {
  const { courseId = '', lessonId = '' } = useParams()
  const { course, error, loading, refreshing, refresh } = useAdminCourse(courseId)
  const lesson = course?.lessons.find((l) => l.id === lessonId)
  const processing = lesson?.media.some((m) => m.status === 'processing') ?? false

  // Media status changes on the server (a video finishes converting), so poll while
  // anything is still processing. A failed reload stops polling until Try again.
  useEffect(() => {
    if (!processing || refreshing || error !== undefined) return
    const timer = setTimeout(refresh, MEDIA_POLL_MS)
    return () => clearTimeout(timer)
  }, [processing, refreshing, error, course, refresh])

  if (loading) return <Loading />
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
      <LessonEditor key={lesson.id} courseId={course.id} lesson={lesson} refreshing={refreshing} onSaved={refresh} />
    </section>
  )
}

const MEDIA_POLL_MS = 5000
const ALT_PLACEHOLDER = 'Describe the image'

interface EditorProps {
  courseId: string
  lesson: AdminLesson
  refreshing: boolean
  onSaved(): void
}

function LessonEditor({ courseId, lesson, refreshing, onSaved }: EditorProps) {
  const [title, setTitle] = useState(lesson.title)
  const [content, setContent] = useState(lesson.content)
  const textarea = useRef<HTMLTextAreaElement>(null)
  const selectAfterInsert = useRef<[number, number] | null>(null)
  // Until the admin has been in the text, the caret is wherever the browser left it
  // (Chrome: the start), so an insert then goes at the end instead.
  const textUsed = useRef(false)
  useEffect(() => {
    const el = textarea.current
    const mark = () => {
      textUsed.current = true
    }
    el?.addEventListener('focus', mark, { once: true })
    return () => el?.removeEventListener('focus', mark)
  }, [])
  // The preview may lag behind fast typing instead of slowing the textarea down.
  const previewContent = useDeferredValue(content)
  const [status, setStatus] = useState<PublishStatus>(lesson.status)
  const [errors, setErrors] = useState<FieldErrors>({})
  const formRef = useFocusFirstError(errors)
  const [message, setMessage] = useState<string>()
  const [saved, setSaved] = useState(false)
  const [saving, setSaving] = useState(false)

  // After an insert, select the alt text placeholder so the admin can type over it.
  useLayoutEffect(() => {
    const range = selectAfterInsert.current
    if (!range) return
    selectAfterInsert.current = null
    textarea.current?.focus()
    textarea.current?.setSelectionRange(...range)
  }, [content])

  /** Puts an image block at the cursor, as its own paragraph (blank lines around it). */
  function insertImage(mediaId: string) {
    const el = textUsed.current ? textarea.current : null
    const start = el?.selectionStart ?? content.length
    const end = el?.selectionEnd ?? content.length
    const before = content.slice(0, start)
    const after = content.slice(end)
    const lead = before === '' || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
    const trail = after === '' || after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n'
    const block = `![${ALT_PLACEHOLDER}](${API_BASE}/media/${mediaId}/thumbnail)`
    const altStart = before.length + lead.length + 2
    setContent(before + lead + block + trail + after)
    setSaved(false)
    selectAfterInsert.current = [altStart, altStart + ALT_PLACEHOLDER.length]
  }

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
          <TextField
            name="content"
            label="Content"
            value={content}
            onChange={setContent}
            error={errors.content}
            multiline
            rows={18}
            textareaRef={textarea}
          />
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
      <LessonMediaPanel courseId={courseId} lessonId={lesson.id} media={lesson.media} refreshing={refreshing} onChanged={onSaved} onInsert={insertImage} />
    </>
  )
}
