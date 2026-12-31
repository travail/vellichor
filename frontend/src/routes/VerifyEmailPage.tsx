import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link, Navigate, useParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { ApiError } from '../api/client'
import { signUpKeys } from '../api/queryKeys'
import { completeSignUp, verifySignUpToken } from '../api/signup'
import { useAuth } from '../auth/auth-context'
import {
  MAX_PASSWORD_BYTES,
  MAX_USERNAME_LENGTH,
  MIN_PASSWORD_LENGTH,
  MIN_USERNAME_LENGTH,
  passwordProblem,
  passwordTooLong,
  usernameProblem,
} from '../auth/authValidation'
import { ErrorNotice } from '../components/ErrorNotice'
import { PageSkeleton } from '../components/Skeleton'
import { inputClass, primaryButtonClass } from '../components/ui'

function CompleteForm({ token, email }: { token: string; email: string }) {
  const { signIn } = useAuth()
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)

  // The name is checked while it is typed, the rest once the form is sent.
  const nameError = name || submitted ? usernameProblem(name) : undefined
  // A password that is too long is reported at once; typing cannot fix it.
  const passwordError = submitted ? passwordProblem(password) : passwordTooLong(password)
  const confirmationError = submitted && password !== confirmation ? 'The passwords do not match.' : undefined

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setSubmitted(true)
    if (usernameProblem(name) || passwordProblem(password) || password !== confirmation) return
    setError(undefined)
    setPending(true)
    try {
      const user = await completeSignUp({ token, name, password })
      // The page moves on by itself once the session is stored.
      signIn(user)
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
          <input
            type="email"
            autoComplete="username"
            readOnly
            value={email}
            className={`${inputClass} bg-surface-subtle`}
          />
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
          <p id="name-help" className={`mt-1 text-xs ${nameError ? 'text-danger-text' : 'text-ink-muted'}`}>
            {nameError ??
              `${MIN_USERNAME_LENGTH} to ${MAX_USERNAME_LENGTH} lowercase letters, digits, "-" or "_", starting and ending with a letter or a digit.`}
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
          <p id="password-help" className={`mt-1 text-xs ${passwordError ? 'text-danger-text' : 'text-ink-muted'}`}>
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
            <p id="confirmation-error" className="mt-1 text-xs text-danger-text">
              {confirmationError}
            </p>
          )}
        </div>
        <button type="submit" disabled={pending} className={`${primaryButtonClass} w-full`}>
          Create account
        </button>
      </form>
    </>
  )
}

export function VerifyEmailPage() {
  const { auth } = useAuth()
  const { token = '' } = useParams()
  const { data, error: rawError, isLoading, refetch } = useQuery({
    queryKey: signUpKeys.verify(token),
    queryFn: ({ signal }) => verifySignUpToken(token, signal),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const error = rawError ? asApiError(rawError) : undefined

  // Also where a completed sign-up goes: to the bookmark list.
  if (auth.status === 'signed-in') return <Navigate to="/" replace />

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
          <ErrorNotice error={error} onRetry={() => void refetch()} />
        </div>
      ) : (
        isLoading && (
          <div className="mt-4">
            <PageSkeleton />
          </div>
        )
      )}
    </div>
  )
}
