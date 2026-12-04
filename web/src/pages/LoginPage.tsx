import { Link, Navigate, useLocation } from 'react-router'
import { useAuth } from '../auth/context'
import { redirectTarget, type LoginRedirectState } from '../auth/redirect'
import { validateLogin } from '../auth/validation'
import { AuthForm } from './AuthForm'

export function LoginPage() {
  const { status, login } = useAuth()
  const location = useLocation()
  const state = (location.state ?? {}) as LoginRedirectState

  if (status === 'authenticated') return <Navigate to={redirectTarget(state)} replace />

  return (
    <AuthForm
      title="Log in"
      submitLabel="Log in"
      passwordAutoComplete="current-password"
      notice={state.notice}
      validate={validateLogin}
      submit={login}
      footer={
        <>
          No account yet?{' '}
          <Link to="/register" state={{ from: state.from }}>
            Register
          </Link>
        </>
      }
    />
  )
}
