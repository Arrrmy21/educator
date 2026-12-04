import type { ReactNode } from 'react'
import { Link, NavLink, Route, Routes } from 'react-router'
import { AuthProvider } from './auth/AuthProvider'
import { useAuth } from './auth/context'
import { RequireAuth } from './auth/RequireAuth'
import { CourseListPage } from './pages/CourseListPage'
import { CoursePage } from './pages/CoursePage'
import { LessonPage } from './pages/LessonPage'
import { LoginPage } from './pages/LoginPage'
import { MyCoursesPage } from './pages/MyCoursesPage'
import { NotFoundPage } from './pages/NotFoundPage'
import { ProfilePage } from './pages/ProfilePage'
import { RegisterPage } from './pages/RegisterPage'

const signedIn = (page: ReactNode) => <RequireAuth>{page}</RequireAuth>

function TopBar() {
  const { status } = useAuth()
  return (
    <header className="topbar">
      <Link to="/" className="brand">
        Educator
      </Link>
      {status === 'authenticated' && (
        <nav className="topnav" aria-label="Main">
          <NavLink to="/" end>
            Courses
          </NavLink>
          <NavLink to="/my-courses">My courses</NavLink>
          <NavLink to="/profile">Profile</NavLink>
        </nav>
      )}
    </header>
  )
}

export function App() {
  return (
    <AuthProvider>
      <TopBar />
      <main>
        <Routes>
          <Route path="/" element={signedIn(<CourseListPage />)} />
          <Route path="/courses/:courseId" element={signedIn(<CoursePage />)} />
          <Route path="/courses/:courseId/lessons/:lessonId" element={signedIn(<LessonPage />)} />
          <Route path="/my-courses" element={signedIn(<MyCoursesPage />)} />
          <Route path="/profile" element={signedIn(<ProfilePage />)} />
          <Route path="/login" element={<LoginPage />} />
          <Route path="/register" element={<RegisterPage />} />
          <Route path="*" element={<NotFoundPage />} />
        </Routes>
      </main>
    </AuthProvider>
  )
}
