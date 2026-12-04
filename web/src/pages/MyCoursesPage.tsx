import { Link } from 'react-router'
import { listMyProgress } from '../api/progress'
import { usePagedList } from '../api/usePagedList'
import { LoadError, LoadMore, Loading } from './LoadError'

export function MyCoursesPage() {
  const list = usePagedList(listMyProgress)

  return (
    <section className="page">
      <h1>My courses</h1>
      {list.loadingFirst && <Loading />}
      {!list.loadingFirst && list.items.length === 0 && !list.error && (
        <p className="status">
          You haven't enrolled in a course yet. <Link to="/">Browse courses</Link>
        </p>
      )}
      {list.items.length > 0 && (
        <ul className="course-list">
          {list.items.map((c) => (
            <li key={c.course_id}>
              <Link to={`/courses/${c.course_id}`} className={c.completed ? 'course-link completed' : 'course-link'}>
                <strong>
                  {c.title || 'Course details are on their way…'}
                  {c.completed && <span className="badge">Completed</span>}
                </strong>
                <progress max={100} value={c.completion_percent} aria-label={`Progress in ${c.title || 'this course'}`} />
                <span>
                  {c.completed_lessons} of {c.total_lessons} {c.total_lessons === 1 ? 'lesson' : 'lessons'} completed ·{' '}
                  {c.completion_percent}%
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {list.error !== null && <LoadError error={list.error} what="your courses" onRetry={list.retry} />}
      <LoadMore list={list} />
    </section>
  )
}
