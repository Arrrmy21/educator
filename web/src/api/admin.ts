import { apiRequest } from './client'
import type { Page } from './courses'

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

export interface LessonMedia {
  id: string
  type: 'video' | 'image' | null
  status: 'processing' | 'ready' | 'failed'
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
