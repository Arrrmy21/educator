import { apiRequest, logoutSession, setAccessToken, type TokenResponse } from './client'

export interface User {
  id: string
  email: string
  role: 'student' | 'admin'
  created_at: string
}

export function register(email: string, password: string): Promise<User> {
  return apiRequest<User>('/auth/register', { method: 'POST', body: { email, password } })
}

export async function login(email: string, password: string): Promise<void> {
  const token = await apiRequest<TokenResponse>('/auth/login', { method: 'POST', body: { email, password } })
  setAccessToken(token.access_token)
}

/** Ends the session on the server; throws, keeping the session, if the server did not confirm. */
export function logout(): Promise<void> {
  return logoutSession()
}

export function getCurrentUser(): Promise<User> {
  return apiRequest<User>('/users/me', { auth: true })
}
