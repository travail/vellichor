import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { asApiError } from '../api/asApiError'
import { requestPasswordReset } from '../api/account'
import { ApiError } from '../api/client'
import { ErrorNotice } from '../components/ErrorNotice'
import { inputClass, primaryButtonClass } from '../components/ui'

export function PasswordResetRequestPage() {
  const [email, setEmail] = useState('')
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)
  const [submitted, setSubmitted] = useState(false)

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setError(undefined)
    setPending(true)
    try {
      await requestPasswordReset({ email })
      setSubmitted(true)
    } catch (caught) {
      setError(asApiError(caught))
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="mx-auto max-w-sm">
      <h1 className="text-xl font-semibold">Reset password</h1>

      {submitted ? (
        <div className="mt-4 space-y-4">
          <p className="text-sm text-ink-secondary">
            Request accepted. Email delivery is not configured yet, so no email was sent.
          </p>
          <div className="flex flex-col gap-2 text-sm">
            <Link to="/password-reset/confirm" className="underline">
              Have a reset token?
            </Link>
            <Link to="/signin" className="underline">
              Back to sign in
            </Link>
          </div>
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
                className={inputClass}
              />
            </label>
            <button type="submit" disabled={pending} className={`${primaryButtonClass} w-full`}>
              Request password reset
            </button>
          </form>

          <p className="mt-4 text-sm text-ink-muted">
            <Link to="/signin" className="underline">
              Back to sign in
            </Link>
          </p>
        </>
      )}
    </div>
  )
}
