import { createContext, useContext } from 'react'
import type { User } from '../api/auth'

export type AuthStatus = 'loading' | 'authenticated' | 'anonymous'

/** The signed-in user from GET /users/me; 'none' while nobody is signed in. */
export type CurrentUser =
  | { state: 'none' }
  | { state: 'loading' }
  | { state: 'ready'; user: User }
  | { state: 'error'; error: unknown }

export interface AuthContextValue {
  status: AuthStatus
  /** Who is signed in. The role only decides what the UI shows; the server enforces it. */
  user: CurrentUser
  /** Loads the user again after an error. */
  reloadUser(): void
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
