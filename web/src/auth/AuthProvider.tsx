import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import * as authApi from '../api/auth'
import { ApiError, onSessionExpired, refreshSession, setAccessToken } from '../api/client'
import { AuthContext, type AuthStatus, type CurrentUser } from './context'

interface LoadedUser {
  key: string
  result: CurrentUser
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>('loading')
  // Bumped by every login and session restore, so a new session loads its own user.
  const [session, setSession] = useState(0)
  const [userAttempt, setUserAttempt] = useState(0)
  const [loadedUser, setLoadedUser] = useState<LoadedUser | null>(null)

  useEffect(() => {
    let active = true
    // The access token does not survive a reload; the refresh cookie restores the session.
    // Any failure (no cookie, Redis down, network) starts the user at the login page.
    // A login or logout that finished first wins over this late result.
    const settle = (next: AuthStatus) => active && setStatus((current) => (current === 'loading' ? next : current))
    refreshSession().then(
      (ok) => {
        settle(ok ? 'authenticated' : 'anonymous')
        if (ok && active) setSession((n) => n + 1)
      },
      () => settle('anonymous'),
    )
    const unsubscribe = onSessionExpired(() => setStatus('anonymous'))
    return () => {
      active = false
      unsubscribe()
    }
  }, [])

  const login = useCallback(async (email: string, password: string) => {
    await authApi.login(email, password)
    setStatus('authenticated')
    setSession((n) => n + 1)
  }, [])

  // Errors propagate: until the server confirms, the refresh cookie may still restore the session.
  const logout = useCallback(async () => {
    await authApi.logout()
    setStatus('anonymous')
  }, [])

  const endSession = useCallback(() => {
    setAccessToken(null)
    setStatus('anonymous')
  }, [])

  const userKey = `${session}:${userAttempt}`
  useEffect(() => {
    if (status !== 'authenticated') return
    let active = true
    authApi.getCurrentUser().then(
      (user) => active && setLoadedUser({ key: userKey, result: { state: 'ready', user } }),
      (error: unknown) => {
        if (!active) return
        // A token can outlive its user (validation is stateless): treat that as logged out.
        if (error instanceof ApiError && (error.status === 401 || error.code === 'user_not_found')) {
          endSession()
          return
        }
        setLoadedUser({ key: userKey, result: { state: 'error', error } })
      },
    )
    return () => {
      active = false
    }
  }, [status, userKey, endSession])

  const reloadUser = useCallback(() => setUserAttempt((n) => n + 1), [])
  // A result belongs to the session and attempt that loaded it; a newer one shows as loading.
  const user = useMemo<CurrentUser>(
    () => (status !== 'authenticated' ? { state: 'none' } : loadedUser?.key === userKey ? loadedUser.result : { state: 'loading' }),
    [status, loadedUser, userKey],
  )

  const value = useMemo(
    () => ({ status, user, reloadUser, login, logout, endSession }),
    [status, user, reloadUser, login, logout, endSession],
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
