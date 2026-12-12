import { useState, type FormEvent } from 'react'
import { Link, Navigate } from 'react-router'
import { asApiError } from '../api/asApiError'
import { ApiError } from '../api/client'
import { startSignUp } from '../api/signup'
import { useAuth } from '../auth/auth-context'
import { ErrorNotice } from '../components/ErrorNotice'
import { GoogleAuthButton } from '../components/GoogleAuthButton'

export function SignUpPage() {
  const { auth } = useAuth()
  const [email, setEmail] = useState('')
  const [sentTo, setSentTo] = useState<string>()
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)

  if (auth.status !== 'anonymous') return <Navigate to="/" replace />

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setError(undefined)
    setPending(true)
    try {
      await startSignUp({ email })
      setSentTo(email)
    } catch (caught) {
      const apiError = asApiError(caught)
      // A 400 with detail comes from the generated validation, which has no
      // message to show. The browser accepts some addresses that the backend
      // does not. A 500 carries detail too.
      setError(
        apiError.status === 400 && apiError.detail ? new ApiError(400, 'Enter a valid email address.') : apiError,
      )
    }
    setPending(false)
  }

  return (
    <div className="mx-auto max-w-sm">
      <h1 className="text-xl font-semibold">Sign up</h1>

      {sentTo ? (
        <div className="mt-4 space-y-2 text-sm">
          <p role="status">
            We sent a verification email to <strong>{sentTo}</strong>. Open the link in it within 1 hour to continue.
          </p>
          <button type="button" onClick={() => setSentTo(undefined)} className="underline">
            Use another email address
          </button>
        </div>
      ) : (
        <>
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
                className="mt-1 w-full rounded border border-gray-300 px-3 py-2"
              />
            </label>
            <button
              type="submit"
              disabled={pending}
              className="w-full rounded bg-gray-900 px-3 py-2 text-white hover:bg-gray-700 disabled:opacity-50"
            >
              Send verification email
            </button>
          </form>

          <div className="mt-4 border-t border-gray-200 pt-4">
            <GoogleAuthButton
              label="Sign up with Google"
              from="/"
              disabled={pending}
              onPendingChange={setPending}
              onError={setError}
            />
          </div>
        </>
      )}

      <p className="mt-4 text-sm text-gray-600">
        Already have an account?{' '}
        <Link to="/signin" className="underline">
          Sign in
        </Link>
      </p>
    </div>
  )
}
