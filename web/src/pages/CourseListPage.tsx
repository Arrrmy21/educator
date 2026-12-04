import { Link } from 'react-router'
import { listCourses } from '../api/courses'
import { usePagedList } from '../api/usePagedList'
import { LoadError, LoadMore, Loading } from './LoadError'

export function CourseListPage() {
  const list = usePagedList(listCourses)

  return (
    <section className="page">
      <h1>Courses</h1>
      {list.loadingFirst && <Loading />}
      {!list.loadingFirst && list.items.length === 0 && !list.error && <p className="status">No courses are published yet.</p>}
      {list.items.length > 0 && (
        <ul className="course-list">
          {list.items.map((c) => (
            <li key={c.id}>
              <Link to={`/courses/${c.id}`} className="course-link">
                <strong>{c.title}</strong>
                {c.description && <span>{c.description}</span>}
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
