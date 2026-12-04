import { useEffect, useState } from 'react'
import { getCurrentUser, type User } from '../api/auth'
import { ApiError } from '../api/client'
import { describeError } from '../api/errors'
import { useAuth } from '../auth/context'

export function ProfilePage() {
  const { logout, endSession } = useAuth()
  const [user, setUser] = useState<User | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loggingOut, setLoggingOut] = useState(false)

  async function handleLogout() {
    setLoggingOut(true)
    setError(null)
    try {
      await logout()
    } catch (err) {
      setError(`Couldn't log out. ${describeError(err).message ?? ''}`.trim())
      setLoggingOut(false)
    }
  }

  useEffect(() => {
    let active = true
    getCurrentUser().then(
      (u) => active && setUser(u),
      (err: unknown) => {
        if (!active) return
        // A token can outlive its user (validation is stateless): treat that as logged out.
        if (err instanceof ApiError && (err.status === 401 || err.code === 'user_not_found')) {
          endSession()
          return
        }
        setError(describeError(err).message ?? 'Could not load your profile.')
      },
    )
    return () => {
      active = false
    }
  }, [endSession])

  return (
    <section className="card">
      <h1>Your profile</h1>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {!user && !error && (
        <p role="status" className="status">
          Loading…
        </p>
      )}
      {user && (
        <dl className="profile">
          <dt>Email</dt>
          <dd>{user.email}</dd>
          <dt>Role</dt>
          <dd>{user.role}</dd>
          <dt>Member since</dt>
          <dd>{new Date(user.created_at).toLocaleDateString()}</dd>
        </dl>
      )}
      <button type="button" className="secondary" disabled={loggingOut} onClick={() => void handleLogout()}>
        {loggingOut ? 'Logging out…' : 'Log out'}
      </button>
    </section>
  )
}
