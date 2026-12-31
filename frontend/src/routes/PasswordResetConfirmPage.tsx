import { useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { confirmPasswordReset } from '../api/account'
import { ApiError } from '../api/client'
import { useAuth } from '../auth/auth-context'
import { ErrorNotice } from '../components/ErrorNotice'

const inputClass = 'mt-1 w-full rounded border border-gray-300 px-3 py-2'

export function PasswordResetConfirmPage() {
  const { clearSession } = useAuth()
  const [searchParams] = useSearchParams()
  const [token, setToken] = useState(() => searchParams.get('token') ?? '')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)
  const [done, setDone] = useState(false)

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setError(undefined)
    setPending(true)
    try {
      await confirmPasswordReset({ token, password })
      clearSession()
      setDone(true)
    } catch (caught) {
      setError(asApiError(caught))
      setPending(false)
    }
  }

  if (done) {
    return (
      <div className="mx-auto max-w-sm space-y-4">
        <h1 className="text-xl font-semibold">Set a new password</h1>
        <p className="text-sm text-gray-700">
          Your password has been updated and all sessions have been signed out.
        </p>
        <Link to="/signin" className="inline-block underline">
          Sign in
        </Link>
      </div>
    )
  }

  return (
    <div className="mx-auto max-w-sm">
      <h1 className="text-xl font-semibold">Set a new password</h1>

      {error && (
        <div className="mt-4">
          <ErrorNotice error={error} />
        </div>
      )}

      <form className="mt-4 space-y-4" onSubmit={handleSubmit}>
        <label className="block text-sm">
          Reset token
          <input
            type="text"
            required
            value={token}
            onChange={(event) => setToken(event.target.value)}
            className={inputClass}
          />
        </label>
        <label className="block text-sm">
          New password
          <input
            type="password"
            autoComplete="new-password"
            required
            minLength={12}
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
          Reset password
        </button>
      </form>
    </div>
  )
}
