import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { linkGoogle } from '../api/account'
import { asApiError } from '../api/asApiError'
import { completeGoogleSignIn } from '../api/auth'
import { ApiError } from '../api/client'
import { accountKeys } from '../api/queryKeys'
import { useAuth, type SignInState } from '../auth/auth-context'
import { clearPendingGoogleSignIn, readPendingGoogleSignIn, type GoogleAuthMode } from '../auth/googleSignIn'
import { returnPath } from '../auth/returnPath'
import { useIsMounted } from '../auth/useIsMounted'
import { ErrorNotice } from '../components/ErrorNotice'
import { PageSkeleton } from '../components/Skeleton'

type Callback = { from: string; mode: GoogleAuthMode } & ({ code: string; state: string } | { error: ApiError })

// Only reads, so that rendering twice gives the same answer.
function checkCallback(params: URLSearchParams): Callback {
  const pending = readPendingGoogleSignIn()
  const mode: GoogleAuthMode = pending?.mode === 'link' ? 'link' : 'signin'
  const from = mode === 'link' ? '/settings' : returnPath(pending?.from)
  const code = params.get('code')
  const state = params.get('state')

  if (params.get('error')) {
    return {
      from,
      mode,
      error: new ApiError(
        0,
        mode === 'link'
          ? 'Google account linking was cancelled or refused.'
          : 'Google sign-in was cancelled or refused.',
      ),
    }
  }
  // Keep the per-tab state check as defense in depth alongside the backend's
  // HttpOnly cookie binding.
  if (!code || !state || state !== pending?.state) {
    return {
      from,
      mode,
      error: new ApiError(
        0,
        mode === 'link'
          ? 'This link request is not valid. Start again from account settings.'
          : 'This sign-in link is not valid. Start again from the sign-in page.',
      ),
    }
  }
  return { from, mode, code, state }
}

export function GoogleCallbackPage() {
  const { signIn } = useAuth()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const [callback] = useState(() => checkCallback(params))
  const [failure, setFailure] = useState<ApiError>()
  const sent = useRef(false)
  const isMounted = useIsMounted()

  useEffect(() => {
    // An authorization code works once, so send it once.
    if ('error' in callback || sent.current) return
    sent.current = true
    clearPendingGoogleSignIn()
    if (callback.mode === 'link') {
      linkGoogle({ code: callback.code, state: callback.state })
        .then(async () => {
          await queryClient.invalidateQueries({ queryKey: accountKeys.me() })
          if (isMounted()) return navigate('/settings', { replace: true })
        })
        .catch((caught: unknown) => {
          if (!isMounted()) return
          const apiError = asApiError(caught)
          setFailure(
            apiError.status === 501 ? new ApiError(501, 'Google sign-in is not set up on this server.') : apiError,
          )
        })
      return
    }
    completeGoogleSignIn({ code: callback.code, state: callback.state })
      .then((user) => {
        // The user asked to sign in, so finish that even if they have moved on.
        signIn(user)
        if (isMounted()) return navigate(callback.from, { replace: true })
      })
      .catch((caught: unknown) => {
        if (!isMounted()) return
        const apiError = asApiError(caught)
        setFailure(
          apiError.status === 501 ? new ApiError(501, 'Google sign-in is not set up on this server.') : apiError,
        )
      })
  }, [callback, signIn, queryClient, navigate, isMounted])

  const error = 'error' in callback ? callback.error : failure
  const state: SignInState = { from: callback.from }

  return (
    <div className="mx-auto max-w-sm">
      <h1 className="text-xl font-semibold">
        {callback.mode === 'link' ? 'Linking Google account' : 'Signing in with Google'}
      </h1>
      {error ? (
        <div className="mt-4 space-y-4">
          <ErrorNotice error={error} />
          {callback.mode === 'link' ? (
            <Link to="/settings" className="text-sm underline">
              Back to account settings
            </Link>
          ) : (
            <Link to="/signin" state={state} className="text-sm underline">
              Back to sign in
            </Link>
          )}
        </div>
      ) : (
        <div className="mt-4">
          <PageSkeleton />
        </div>
      )}
    </div>
  )
}
