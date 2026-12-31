import { useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { confirmEmailChange } from '../api/account'
import { ApiError } from '../api/client'
import { useAuth } from '../auth/auth-context'
import { ErrorNotice } from '../components/ErrorNotice'

const inputClass = 'mt-1 w-full rounded border border-gray-300 px-3 py-2'

export function ConfirmEmailChangePage() {
  const { clearSession } = useAuth()
  const [searchParams] = useSearchParams()
  const [token, setToken] = useState(() => searchParams.get('token') ?? '')
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)
  const [done, setDone] = useState(false)

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setError(undefined)
    setPending(true)
    try {
      await confirmEmailChange({ token })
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
        <h1 className="text-xl font-semibold">Confirm email change</h1>
        <p className="text-sm text-gray-700">
          Your email address has been updated and all sessions have been signed out.
        </p>
        <Link to="/signin" className="inline-block underline">
          Sign in
        </Link>
      </div>
    )
  }

  return (
    <div className="mx-auto max-w-sm">
      <h1 className="text-xl font-semibold">Confirm email change</h1>
      <p className="mt-2 text-sm text-gray-600">
        Submit the verification token below to complete your email change. You will be asked to sign in again.
      </p>

      {error && (
        <div className="mt-4">
          <ErrorNotice error={error} />
        </div>
      )}

      <form className="mt-4 space-y-4" onSubmit={handleSubmit}>
        <label className="block text-sm">
          Verification token
          <input
            type="text"
            required
            value={token}
            onChange={(event) => setToken(event.target.value)}
            className={inputClass}
          />
        </label>
        <button
          type="submit"
          disabled={pending}
          className="w-full rounded bg-gray-900 px-3 py-2 text-white hover:bg-gray-700 disabled:opacity-50"
        >
          Confirm email change
        </button>
      </form>
    </div>
  )
}
