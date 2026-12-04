import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import * as authApi from '../api/auth'
import { onSessionExpired, refreshSession, setAccessToken } from '../api/client'
import { AuthContext, type AuthStatus } from './context'

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>('loading')

  useEffect(() => {
    let active = true
    // The access token does not survive a reload; the refresh cookie restores the session.
    // Any failure (no cookie, Redis down, network) starts the user at the login page.
    // A login or logout that finished first wins over this late result.
    const settle = (next: AuthStatus) => active && setStatus((current) => (current === 'loading' ? next : current))
    refreshSession().then(
      (ok) => settle(ok ? 'authenticated' : 'anonymous'),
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

  const value = useMemo(() => ({ status, login, logout, endSession }), [status, login, logout, endSession])
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
