import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { createCourse, listAdminCourses } from '../api/admin'
import { usePagedList } from '../api/usePagedList'
import { LoadError, LoadMore, Loading } from '../pages/LoadError'
import { formErrors, validateCourse, type FieldErrors } from './forms'
import { StatsLine } from './CourseStats'
import { StatusBadge } from './StatusBadge'
import { TextField } from './TextField'
import { useFocusFirstError } from './useFocusFirstError'
import { useStatsSummaries } from './useStatsSummaries'

export function AdminCourseListPage() {
  const list = usePagedList(listAdminCourses)
  const stats = useStatsSummaries(list.items.map((c) => c.id))

  return (
    <section className="page">
      <h1>Manage courses</h1>
      <NewCourseForm />
      <h2>All courses</h2>
      {list.loadingFirst && <Loading />}
      {!list.loadingFirst && list.items.length === 0 && !list.error && <p className="status">No courses yet.</p>}
      {list.items.length > 0 && (
        <ul className="course-list">
          {list.items.map((c) => (
            <li key={c.id}>
              <Link to={`/admin/courses/${c.id}`} className="course-link">
                <strong>
                  {c.title} <StatusBadge status={c.status} />
                </strong>
                {c.description && <span>{c.description}</span>}
                <StatsLine summary={stats.get(c.id)} />
              </Link>
            </li>
          ))}
        </ul>
      )}
      {list.error !== null && <LoadError error={list.error} what="courses" onRetry={list.retry} />}
      <LoadMore list={list} />
    </section>
  )
}

function NewCourseForm() {
  const navigate = useNavigate()
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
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
      const course = await createCourse({ title: title.trim(), description })
      navigate(`/admin/courses/${course.id}`)
    } catch (err) {
      const described = formErrors(err, ['title', 'description'])
      setErrors(described.fields)
      setMessage(described.message)
      setSaving(false)
    }
  }

  return (
    <form ref={formRef} className="admin-form" onSubmit={handleSubmit} noValidate aria-label="New course">
      <h2>New course</h2>
      <TextField name="title" label="Title" value={title} onChange={setTitle} error={errors.title} />
      <TextField name="description" label="Description" value={description} onChange={setDescription} error={errors.description} multiline />
      {message && (
        <p role="alert" className="form-error">
          {message}
        </p>
      )}
      <button type="submit" disabled={saving}>
        {saving ? 'Creating…' : 'Create draft course'}
      </button>
    </form>
  )
}
