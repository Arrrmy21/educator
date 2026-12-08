import { useCallback } from 'react'
import { getCourseStats, type CourseStatsSummary, type Share } from '../api/admin'
import { useApi } from '../api/useApi'
import { LoadError, Loading } from '../pages/LoadError'

const shareText = (s: Share) => `${s.count} (${s.percent}%)`

/** Enrollment and progress of one course's students, from Core. */
export function CourseStats({ courseId }: { courseId: string }) {
  const load = useCallback(() => getCourseStats(courseId), [courseId])
  const [stats, reload] = useApi(load)

  if (stats.state === 'loading') return <Loading />
  if (stats.state === 'error') return <LoadError error={stats.error} what="the statistics" onRetry={reload} />

  const s = stats.data
  return (
    <div className="course-stats">
      <dl className="stats-summary" aria-label="Course statistics">
        <div>
          <dt>Enrolled</dt>
          <dd>{s.enrolled}</dd>
        </div>
        <div>
          <dt>Not started</dt>
          <dd>{shareText(s.not_started)}</dd>
        </div>
        <div>
          <dt>In progress</dt>
          <dd>{shareText(s.in_progress)}</dd>
        </div>
        <div>
          <dt>Completed</dt>
          <dd>{shareText(s.completed)}</dd>
        </div>
        <div>
          <dt>Average completion</dt>
          <dd>{s.average_completion_percent}%</dd>
        </div>
      </dl>
      {s.lessons.length > 0 && (
        <table className="stats-lessons">
          <caption>Per lesson, of {s.enrolled} enrolled</caption>
          <thead>
            <tr>
              <th scope="col">Lesson</th>
              <th scope="col">In progress</th>
              <th scope="col">Completed</th>
            </tr>
          </thead>
          <tbody>
            {s.lessons.map((l) => (
              <tr key={l.lesson_id}>
                <th scope="row">{l.title}</th>
                <td>{shareText(l.started)}</td>
                <td>
                  {shareText(l.completed)}
                  <progress value={l.completed.percent} max={100} aria-label={`${l.title} completed`} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p className="status">
        Students only; published lessons only. Enrollments and lesson changes show up within seconds.{' '}
        <button type="button" className="secondary inline" onClick={reload}>
          Refresh
        </button>
      </p>
    </div>
  )
}

/** One line for the course list: enrolled and completed students. */
export function StatsLine({ summary }: { summary: CourseStatsSummary | undefined }) {
  if (!summary) return null
  return (
    <span className="stats-line">
      {summary.enrolled} enrolled · {shareText(summary.completed)} completed · {summary.average_completion_percent}% average progress
    </span>
  )
}
