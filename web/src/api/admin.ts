import { apiRequest } from './client'
import type { LessonMedia, Page } from './courses'

export type { LessonMedia }

// Admin endpoints of the Content Service (ADR-0006). The server enforces the admin
// role on every one of them; the UI only hides what a student could not use.

export type PublishStatus = 'draft' | 'published'

export interface AdminCourse {
  id: string
  title: string
  description: string
  status: PublishStatus
  created_at: string
  updated_at: string
}

/** A lesson as the lesson write endpoints return it: no media. */
export interface LessonRecord {
  id: string
  course_id: string
  title: string
  content: string
  sort_order: number
  status: PublishStatus
  created_at: string
  updated_at: string
}

export interface AdminLesson extends LessonRecord {
  media: LessonMedia[]
}

export interface AdminCourseDetail extends AdminCourse {
  lessons: AdminLesson[]
}

export interface CourseFields {
  title: string
  description: string
}

export interface LessonFields {
  title: string
  content: string
  sort_order: number
  status: PublishStatus
}

const enc = encodeURIComponent

export function listAdminCourses(cursor?: string): Promise<Page<AdminCourse>> {
  const query = cursor ? `?cursor=${enc(cursor)}` : ''
  return apiRequest<Page<AdminCourse>>(`/content/admin/courses${query}`, { auth: true })
}

export function getAdminCourse(id: string): Promise<AdminCourseDetail> {
  return apiRequest<AdminCourseDetail>(`/content/admin/courses/${enc(id)}`, { auth: true })
}

/** Creates a draft course. */
export function createCourse(fields: CourseFields): Promise<AdminCourse> {
  return apiRequest<AdminCourse>('/content/courses', { method: 'POST', body: fields, auth: true })
}

export function updateCourse(id: string, fields: CourseFields & { status: PublishStatus }): Promise<AdminCourse> {
  return apiRequest<AdminCourse>(`/content/courses/${enc(id)}`, { method: 'PUT', body: fields, auth: true })
}

export function deleteCourse(id: string): Promise<void> {
  return apiRequest<void>(`/content/courses/${enc(id)}`, { method: 'DELETE', auth: true })
}

/** Adds a draft lesson after the course's last one. */
export function createLesson(courseId: string, fields: { title: string; content: string }): Promise<LessonRecord> {
  return apiRequest<LessonRecord>(`/content/courses/${enc(courseId)}/lessons`, { method: 'POST', body: fields, auth: true })
}

export function updateLesson(id: string, fields: LessonFields): Promise<LessonRecord> {
  return apiRequest<LessonRecord>(`/content/lessons/${enc(id)}`, { method: 'PUT', body: fields, auth: true })
}

export function deleteLesson(id: string): Promise<void> {
  return apiRequest<void>(`/content/lessons/${enc(id)}`, { method: 'DELETE', auth: true })
}

/** Links an uploaded media item to the lesson, after its existing media. */
export function attachMedia(lessonId: string, mediaId: string): Promise<LessonMedia> {
  return apiRequest<LessonMedia>(`/content/lessons/${enc(lessonId)}/media`, { method: 'POST', body: { media_id: mediaId }, auth: true })
}

/** Removes the link only; the file stays in Media. */
export function detachMedia(lessonId: string, mediaId: string): Promise<void> {
  return apiRequest<void>(`/content/lessons/${enc(lessonId)}/media/${enc(mediaId)}`, { method: 'DELETE', auth: true })
}

/** Sets the order of the lesson's media; the list must name exactly the attached items. */
export function reorderMedia(lessonId: string, mediaIds: string[]): Promise<{ media: LessonMedia[] }> {
  return apiRequest<{ media: LessonMedia[] }>(`/content/lessons/${enc(lessonId)}/media`, {
    method: 'PUT',
    body: { media_ids: mediaIds },
    auth: true,
  })
}

// Course statistics come from Core, which has the enrollments and progress.

/** A number of students and its share of the enrolled ones (rounded down). */
export interface Share {
  count: number
  percent: number
}

export interface CourseStatsSummary {
  course_id: string
  /** Published lessons only. */
  total_lessons: number
  /** Enrolled students; admins do not count. */
  enrolled: number
  not_started: Share
  in_progress: Share
  completed: Share
  average_completion_percent: number
}

export interface LessonStats {
  lesson_id: string
  title: string
  /** Started and not yet completed. */
  started: Share
  completed: Share
}

export interface CourseStats extends CourseStatsSummary {
  lessons: LessonStats[]
}

/** At most 100 IDs per call; courses Core has never seen published come back as zeros. */
export function listCourseStats(ids: string[]): Promise<{ data: CourseStatsSummary[] }> {
  return apiRequest<{ data: CourseStatsSummary[] }>(`/stats/courses?ids=${ids.map(encodeURIComponent).join(',')}`, { auth: true })
}

export function getCourseStats(id: string): Promise<CourseStats> {
  return apiRequest<CourseStats>(`/stats/courses/${encodeURIComponent(id)}`, { auth: true })
}
