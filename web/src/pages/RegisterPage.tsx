import { Link, Navigate, useLocation, useNavigate } from 'react-router'
import { register } from '../api/auth'
import { useAuth } from '../auth/context'
import { redirectTarget, type LoginRedirectState } from '../auth/redirect'
import { validateRegistration } from '../auth/validation'
import { AuthForm } from './AuthForm'

export function RegisterPage() {
  const { status, login } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const state = (location.state ?? {}) as LoginRedirectState

  if (status === 'authenticated') return <Navigate to={redirectTarget(state)} replace />

  async function submit(email: string, password: string) {
    await register(email, password)
    try {
      await login(email, password)
    } catch {
      // The account exists now; registering again would only say the email is taken.
      const next: LoginRedirectState = { from: state.from, notice: 'Account created. Log in to continue.' }
      navigate('/login', { replace: true, state: next })
    }
  }

  return (
    <AuthForm
      title="Create an account"
      submitLabel="Register"
      passwordAutoComplete="new-password"
      validate={validateRegistration}
      submit={submit}
      footer={
        <>
          Already registered?{' '}
          <Link to="/login" state={{ from: state.from }}>
            Log in
          </Link>
        </>
      }
    />
  )
}
