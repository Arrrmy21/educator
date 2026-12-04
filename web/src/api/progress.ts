import { apiRequest } from './client'
import type { Page } from './courses'

export type LessonStatus = 'not_started' | 'started' | 'completed'

export interface LessonProgress {
  lesson_id: string
  title: string
  status: LessonStatus
  completed_at?: string
}

export interface CourseProgress {
  course_id: string
  /** Empty until Core has received the course's details. */
  title: string
  enrolled_at: string
  total_lessons: number
  completed_lessons: number
  completion_percent: number
  completed: boolean
  lessons: LessonProgress[]
}

export function listMyProgress(cursor?: string): Promise<Page<CourseProgress>> {
  const query = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
  return apiRequest<Page<CourseProgress>>(`/users/me/progress${query}`, { auth: true })
}

/** 403 not_enrolled while Core has not yet received the enrollment (usually under a second). */
export function getCourseProgress(courseId: string): Promise<CourseProgress> {
  return apiRequest<CourseProgress>(`/users/me/progress/${encodeURIComponent(courseId)}`, { auth: true })
}

export function recordProgress(lessonId: string, status: 'started' | 'completed'): Promise<void> {
  return apiRequest<void>('/progress', { method: 'POST', body: { lesson_id: lessonId, status }, auth: true }).then(() => undefined)
}
