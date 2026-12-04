/** Router state for /login and /register: where to return afterwards, plus an optional message. */
export interface LoginRedirectState {
  from?: string
  notice?: string
}

/** Where to go after login: only same-origin paths, never `//host` or a full URL. */
export function redirectTarget(state: LoginRedirectState): string {
  const from = state.from
  return from && from.startsWith('/') && !from.startsWith('//') ? from : '/'
}
