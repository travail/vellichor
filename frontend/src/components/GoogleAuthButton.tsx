import { useEffect, useRef, useState } from 'react'
import { asApiError } from '../api/asApiError'
import { getGoogleAuthUrl } from '../api/auth'
import { ApiError } from '../api/client'
import { savePendingGoogleSignIn, type GoogleAuthMode } from '../auth/googleSignIn'
import { useIsMounted } from '../auth/useIsMounted'
import { secondaryButtonClass } from './ui'

type GoogleAuthButtonProps = {
  label: string
  from: string
  mode?: GoogleAuthMode
  fullWidth?: boolean
  disabled: boolean
  onPendingChange: (pending: boolean) => void
  onError: (error: ApiError | undefined) => void
}

export function GoogleAuthButton({
  label,
  from,
  mode,
  fullWidth = true,
  disabled,
  onPendingChange,
  onError,
}: GoogleAuthButtonProps) {
  const [unavailable, setUnavailable] = useState(false)
  const isMounted = useIsMounted()
  const onPendingChangeRef = useRef(onPendingChange)

  useEffect(() => {
    onPendingChangeRef.current = onPendingChange
  }, [onPendingChange])

  // The browser's back button can restore this page from its cache as it was
  // when it left for Google, with the buttons still disabled.
  useEffect(() => {
    const restore = (event: PageTransitionEvent) => {
      if (event.persisted) onPendingChangeRef.current(false)
    }
    window.addEventListener('pageshow', restore)
    return () => window.removeEventListener('pageshow', restore)
  }, [])

  async function handleGoogle() {
    onError(undefined)
    onPendingChange(true)
    try {
      const { authUrl } = await getGoogleAuthUrl()
      // Leaving for Google now would take the user away from another page.
      if (!isMounted()) return
      const state = new URL(authUrl).searchParams.get('state')
      if (!state) throw new ApiError(0, 'Cannot start Google sign-in')
      savePendingGoogleSignIn(mode ? { state, from, mode } : { state, from })
      window.location.assign(authUrl)
    } catch (caught) {
      const apiError = asApiError(caught)
      if (apiError.status === 501) setUnavailable(true)
      else onError(apiError)
      onPendingChange(false)
    }
  }

  return (
    <>
      <button
        type="button"
        onClick={handleGoogle}
        disabled={disabled || unavailable}
        className={fullWidth ? `${secondaryButtonClass} w-full` : secondaryButtonClass}
      >
        {label}
      </button>
      {unavailable && (
        <p role="status" className="mt-2 text-sm text-ink-muted">
          Google sign-in is not set up on this server.
        </p>
      )}
    </>
  )
}
