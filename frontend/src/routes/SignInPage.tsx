import { useEffect, useState, type FormEvent } from 'react'
import { Link, Navigate, useLocation } from 'react-router'
import { asApiError } from '../api/asApiError'
import { getGoogleAuthUrl, signInWithPassword } from '../api/auth'
import { ApiError } from '../api/client'
import { useAuth, type SignInState } from '../auth/auth-context'
import { savePendingGoogleSignIn } from '../auth/googleSignIn'
import { returnPath } from '../auth/returnPath'
import { useIsMounted } from '../auth/useIsMounted'
import { ErrorNotice } from '../components/ErrorNotice'

const inputClass = 'mt-1 w-full rounded border border-gray-300 px-3 py-2'

export function SignInPage() {
  const { auth, signIn } = useAuth()
  const location = useLocation()
  const from = returnPath((location.state as SignInState | null)?.from)

  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState(false)
  const [googleUnavailable, setGoogleUnavailable] = useState(false)
  const isMounted = useIsMounted()

  // The browser's back button can restore this page from its cache as it was
  // when it left for Google, with the buttons still disabled.
  useEffect(() => {
    const restore = (event: PageTransitionEvent) => {
      if (event.persisted) setPending(false)
    }
    window.addEventListener('pageshow', restore)
    return () => window.removeEventListener('pageshow', restore)
  }, [])

  if (auth.status !== 'anonymous') return <Navigate to={from} replace />

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setError(undefined)
    setPending(true)
    try {
      const { token } = await signInWithPassword({ email, password })
      // The redirect above takes over once the token is stored.
      signIn(token)
    } catch (caught) {
      setError(asApiError(caught))
      setPending(false)
    }
  }

  async function handleGoogle() {
    setError(undefined)
    setPending(true)
    try {
      const { authUrl } = await getGoogleAuthUrl()
      // Leaving for Google now would take the user away from another page.
      if (!isMounted()) return
      const state = new URL(authUrl).searchParams.get('state')
      if (!state) throw new ApiError(0, 'Cannot start Google sign-in')
      savePendingGoogleSignIn({ state, from })
      window.location.assign(authUrl)
    } catch (caught) {
      const apiError = asApiError(caught)
      if (apiError.status === 501) setGoogleUnavailable(true)
      else setError(apiError)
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
        <button
          type="button"
          onClick={handleGoogle}
          disabled={pending || googleUnavailable}
          className="w-full rounded border border-gray-300 px-3 py-2 hover:bg-gray-50 disabled:opacity-50"
        >
          Sign in with Google
        </button>
        {googleUnavailable && (
          <p role="status" className="mt-2 text-sm text-gray-600">
            Google sign-in is not set up on this server.
          </p>
        )}
      </div>

      <p className="mt-4 text-sm text-gray-600">
        No account?{' '}
        <Link to="/signup" className="underline">
          Sign up
        </Link>
      </p>
    </div>
  )
}
