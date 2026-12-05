import { Route, Routes } from 'react-router'
import { NotFoundPage } from '../pages/NotFoundPage'
import { AdminCourseListPage } from './AdminCourseListPage'
import { AdminCoursePage } from './AdminCoursePage'
import { AdminLessonPage } from './AdminLessonPage'

/** The admin pages under /admin, loaded as a separate chunk (React.lazy in App). */
export default function AdminRoutes() {
  return (
    <Routes>
      <Route index element={<AdminCourseListPage />} />
      <Route path="courses/:courseId" element={<AdminCoursePage />} />
      <Route path="courses/:courseId/lessons/:lessonId" element={<AdminLessonPage />} />
      <Route path="*" element={<NotFoundPage />} />
    </Routes>
  )
}
