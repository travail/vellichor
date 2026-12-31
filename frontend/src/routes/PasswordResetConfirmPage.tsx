import { useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { confirmPasswordReset } from '../api/account'
import { ApiError } from '../api/client'
import { useAuth } from '../auth/auth-context'
import { MAX_PASSWORD_BYTES, MIN_PASSWORD_LENGTH, passwordProblem, passwordTooLong } from '../auth/authValidation'
import { ErrorNotice } from '../components/ErrorNotice'
import { inputClass, primaryButtonClass } from '../components/ui'

export function PasswordResetConfirmPage() {
  const { clearSession } = useAuth()
  const [searchParams] = useSearchParams()
  const [token, setToken] = useState(() => searchParams.get('token') ?? '')
  const [password, setPassword] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)
  const [done, setDone] = useState(false)

  // A password that is too long is reported at once; typing cannot fix it.
  const passwordError = submitted ? passwordProblem(password) : passwordTooLong(password)

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setSubmitted(true)
    if (passwordProblem(password)) return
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
        <p className="text-sm text-ink-secondary">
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
        <div>
          <label className="block text-sm">
            New password
            <input
              type="password"
              autoComplete="new-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              aria-invalid={passwordError !== undefined}
              aria-describedby="password-help"
              className={inputClass}
            />
          </label>
          <p id="password-help" className={`mt-1 text-xs ${passwordError ? 'text-danger-text' : 'text-ink-muted'}`}>
            {passwordError ?? `At least ${MIN_PASSWORD_LENGTH} characters and at most ${MAX_PASSWORD_BYTES} bytes.`}
          </p>
        </div>
        <button type="submit" disabled={pending} className={`${primaryButtonClass} w-full`}>
          Reset password
        </button>
      </form>
    </div>
  )
}
