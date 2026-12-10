import { useState, type FormEvent } from 'react'
import { Link, Navigate, useParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { ApiError } from '../api/client'
import { completeSignUp, verifySignUpToken } from '../api/signup'
import { useApiResource } from '../api/useApiResource'
import { useAuth } from '../auth/auth-context'
import { ErrorNotice } from '../components/ErrorNotice'

// The length rules of ValidatePassword in the backend. The minimum counts
// characters (code points), the maximum bytes.
const MIN_PASSWORD_LENGTH = 12
const MAX_PASSWORD_BYTES = 72

// The character and length rules of ValidateUsername in the backend. Reserved
// names are left to the backend, which says why it rejects them.
function nameProblem(name: string): string | undefined {
  if (!/^[a-z0-9_-]*$/.test(name)) return 'Use only lowercase letters, digits, "-" and "_".'
  if (name.length < 3 || name.length > 30) return 'Use 3 to 30 characters.'
  if (!/^[a-z0-9](.*[a-z0-9])?$/.test(name)) return 'Start and end with a letter or a digit.'
}

function passwordTooLong(password: string): string | undefined {
  if (new TextEncoder().encode(password).length > MAX_PASSWORD_BYTES) {
    return `Use at most ${MAX_PASSWORD_BYTES} bytes (${MAX_PASSWORD_BYTES} letters or digits, fewer for other characters).`
  }
}

function passwordProblem(password: string): string | undefined {
  if (!password) return 'Enter a password.'
  // Spreading counts code points, where length would count UTF-16 units.
  if ([...password].length < MIN_PASSWORD_LENGTH) return `Use at least ${MIN_PASSWORD_LENGTH} characters.`
  return passwordTooLong(password)
}

const inputClass = 'mt-1 w-full rounded border border-gray-300 px-3 py-2'

function CompleteForm({ token, email }: { token: string; email: string }) {
  const { signIn } = useAuth()
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)

  // The name is checked while it is typed, the rest once the form is sent.
  const nameError = name || submitted ? nameProblem(name) : undefined
  // A password that is too long is reported at once; typing cannot fix it.
  const passwordError = submitted ? passwordProblem(password) : passwordTooLong(password)
  const confirmationError = submitted && password !== confirmation ? 'The passwords do not match.' : undefined

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setSubmitted(true)
    if (nameProblem(name) || passwordProblem(password) || password !== confirmation) return
    setError(undefined)
    setPending(true)
    try {
      const { token: authToken } = await completeSignUp({ token, name, password })
      // The page moves on by itself once the token is stored.
      signIn(authToken)
    } catch (caught) {
      setError(asApiError(caught))
      setPending(false)
    }
  }

  return (
    <>
      {error && (
        <div className="mt-4 space-y-2">
          <ErrorNotice error={error} />
          <Link to="/signup" className="text-sm underline">
            Start over
          </Link>
        </div>
      )}

      <form className="mt-4 space-y-4" onSubmit={handleSubmit} noValidate>
        <label className="block text-sm">
          Email
          <input type="email" autoComplete="username" readOnly value={email} className={`${inputClass} bg-gray-50`} />
        </label>
        <div>
          <label className="block text-sm">
            Name
            <input
              type="text"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              value={name}
              onChange={(event) => setName(event.target.value)}
              aria-invalid={nameError !== undefined}
              aria-describedby="name-help"
              className={inputClass}
            />
          </label>
          <p id="name-help" className={`mt-1 text-xs ${nameError ? 'text-red-700' : 'text-gray-600'}`}>
            {nameError ?? '3 to 30 lowercase letters, digits, "-" or "_", starting and ending with a letter or a digit.'}
          </p>
        </div>
        <div>
          <label className="block text-sm">
            Password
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
          <p id="password-help" className={`mt-1 text-xs ${passwordError ? 'text-red-700' : 'text-gray-600'}`}>
            {passwordError ?? `At least ${MIN_PASSWORD_LENGTH} characters and at most ${MAX_PASSWORD_BYTES} bytes.`}
          </p>
        </div>
        <div>
          <label className="block text-sm">
            Confirm password
            <input
              type="password"
              autoComplete="new-password"
              value={confirmation}
              onChange={(event) => setConfirmation(event.target.value)}
              aria-invalid={confirmationError !== undefined}
              aria-describedby={confirmationError ? 'confirmation-error' : undefined}
              className={inputClass}
            />
          </label>
          {confirmationError && (
            <p id="confirmation-error" className="mt-1 text-xs text-red-700">
              {confirmationError}
            </p>
          )}
        </div>
        <button
          type="submit"
          disabled={pending}
          className="w-full rounded bg-gray-900 px-3 py-2 text-white hover:bg-gray-700 disabled:opacity-50"
        >
          Create account
        </button>
      </form>
    </>
  )
}

export function VerifyEmailPage() {
  const { auth } = useAuth()
  const { token = '' } = useParams()
  const { data, error, loading, reload } = useApiResource((signal) => verifySignUpToken(token, signal), [token])

  // Also where a completed sign-up goes: to the bookmark list.
  if (auth.status !== 'anonymous') return <Navigate to="/" replace />

  return (
    <div className="mx-auto max-w-sm">
      <h1 className="text-xl font-semibold">Verify email</h1>
      {data ? (
        // The key drops what was typed for another link.
        <CompleteForm key={token} token={token} email={data.email} />
      ) : error?.status === 400 ? (
        <div className="mt-4 space-y-4">
          <ErrorNotice error={new ApiError(400, 'This link is not valid or has expired. Links work for 1 hour.')} />
          <Link to="/signup" className="text-sm underline">
            Start over
          </Link>
        </div>
      ) : error ? (
        <div className="mt-4">
          <ErrorNotice error={error} onRetry={reload} />
        </div>
      ) : (
        loading && <p className="mt-4 text-gray-500">Loading…</p>
      )}
    </div>
  )
}
