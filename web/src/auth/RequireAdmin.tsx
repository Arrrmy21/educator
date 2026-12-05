import type { ReactNode } from 'react'
import { LoadError, Loading } from '../pages/LoadError'
import { useAuth } from './context'
import { RequireAuth } from './RequireAuth'

/**
 * Shows children to admins only. This is convenience, not protection: every admin
 * endpoint checks the role on the server (ADR-0006).
 */
export function RequireAdmin({ children }: { children: ReactNode }) {
  return (
    <RequireAuth>
      <AdminOnly>{children}</AdminOnly>
    </RequireAuth>
  )
}

function AdminOnly({ children }: { children: ReactNode }) {
  const { user, reloadUser } = useAuth()
  if (user.state === 'error') {
    return (
      <section className="page">
        <LoadError error={user.error} what="your account" onRetry={reloadUser} />
      </section>
    )
  }
  if (user.state !== 'ready') return <Loading />
  if (user.user.role !== 'admin') {
    return (
      <section className="page">
        <h1>Admins only</h1>
        <p className="status">This page is for administrators. Your account is a student account.</p>
      </section>
    )
  }
  return children
}
