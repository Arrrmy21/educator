import { createContext, useContext } from 'react'

export type AuthStatus = 'loading' | 'authenticated' | 'anonymous'

export interface AuthContextValue {
  status: AuthStatus
  login(email: string, password: string): Promise<void>
  /** Rejects, leaving the user logged in, when the server did not confirm the logout. */
  logout(): Promise<void>
  /** Drops the local session without calling the server, e.g. when the user no longer exists. */
  endSession(): void
}

export const AuthContext = createContext<AuthContextValue | null>(null)

export function useAuth(): AuthContextValue {
  const value = useContext(AuthContext)
  if (!value) throw new Error('useAuth must be used inside AuthProvider')
  return value
}
