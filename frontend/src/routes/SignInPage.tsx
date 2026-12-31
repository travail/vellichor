import { useState, type FormEvent } from 'react'
import { Link, Navigate, useLocation } from 'react-router'
import { asApiError } from '../api/asApiError'
import { signInWithPassword } from '../api/auth'
import { ApiError } from '../api/client'
import { useAuth, type SignInState } from '../auth/auth-context'
import { returnPath } from '../auth/returnPath'
import { ErrorNotice } from '../components/ErrorNotice'
import { GoogleAuthButton } from '../components/GoogleAuthButton'

const inputClass = 'mt-1 w-full rounded border border-gray-300 px-3 py-2'

export function SignInPage() {
  const { auth, signIn } = useAuth()
  const location = useLocation()
  const from = returnPath((location.state as SignInState | null)?.from)

  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)

  if (auth.status === 'signed-in') return <Navigate to={from} replace />

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setError(undefined)
    setPending(true)
    try {
      const user = await signInWithPassword({ email, password })
      // The redirect above takes over once the session is stored.
      signIn(user)
    } catch (caught) {
      setError(asApiError(caught))
      setPending(false)
    }
  }

  return (
    <div className="mx-auto max-w-sm">
      <h1 className="text-xl font-semibold">Sign in</h1>

      {error && (
        <div className="mt-4">
          <ErrorNotice error={error} />
        </div>
      )}

      <form className="mt-4 space-y-4" onSubmit={handleSubmit}>
        <label className="block text-sm">
          Email
          <input
            type="email"
            autoComplete="email"
            required
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            className={inputClass}
          />
        </label>
        <label className="block text-sm">
          Password
          <input
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            className={inputClass}
          />
        </label>
        <button
          type="submit"
          disabled={pending}
          className="w-full rounded bg-gray-900 px-3 py-2 text-white hover:bg-gray-700 disabled:opacity-50"
        >
          Sign in
        </button>
      </form>

      <div className="mt-4 border-t border-gray-200 pt-4">
        <GoogleAuthButton
          label="Sign in with Google"
          from={from}
          disabled={pending}
          onPendingChange={setPending}
          onError={setError}
        />
      </div>

      <p className="mt-4 text-sm text-gray-600">
        <Link to="/password-reset" className="underline">
          Forgot password?
        </Link>
      </p>

      <p className="mt-2 text-sm text-gray-600">
        No account?{' '}
        <Link to="/signup" className="underline">
          Sign up
        </Link>
      </p>
    </div>
  )
}
