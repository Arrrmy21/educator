import { apiRequest } from './client'

/** One page of a list endpoint; next_cursor is null on the last page. */
export interface Page<T> {
  data: T[]
  next_cursor: string | null
}

export interface CourseSummary {
  id: string
  title: string
  description: string
}

export interface CoursePreview extends CourseSummary {
  lesson_count: number
  lessons: { id: string; title: string; sort_order: number }[]
}

export interface Enrollment {
  course_id: string
  enrolled: boolean
  enrolled_at?: string
}

/** A media item attached to a lesson; students are sent only `ready` ones. */
export interface LessonMedia {
  id: string
  /** Null until Content has heard from Media about the item. */
  type: 'video' | 'image' | null
  status: 'processing' | 'ready' | 'failed'
}

export interface Lesson {
  id: string
  title: string
  content: string
  sort_order: number
  media: LessonMedia[]
}

export interface CourseContent extends CourseSummary {
  lessons: Lesson[]
}

const coursePath = (id: string) => `/content/courses/${encodeURIComponent(id)}`

export function listCourses(cursor?: string): Promise<Page<CourseSummary>> {
  const query = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
  return apiRequest<Page<CourseSummary>>(`/content/courses${query}`, { auth: true })
}

export function getCourse(id: string): Promise<CoursePreview> {
  return apiRequest<CoursePreview>(coursePath(id), { auth: true })
}

export function getEnrollment(id: string): Promise<Enrollment> {
  return apiRequest<Enrollment>(`${coursePath(id)}/enrollment`, { auth: true })
}

export function enroll(id: string): Promise<void> {
  return apiRequest<void>(`${coursePath(id)}/enroll`, { method: 'POST', auth: true })
}

/** Full lessons; the gateway answers 403 not_enrolled unless the user is enrolled. */
export function getCourseContent(id: string): Promise<CourseContent> {
  return apiRequest<CourseContent>(`${coursePath(id)}/content`, { auth: true })
}
