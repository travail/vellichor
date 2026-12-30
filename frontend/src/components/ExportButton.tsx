import { useEffect, useRef, useState } from 'react'
import { ApiError, getSessionEpoch } from '../api/client'
import { exportBookmarks } from '../api/export'
import { useAuth } from '../auth/auth-context'
import { ErrorNotice } from './ErrorNotice'

const pad = (n: number) => String(n).padStart(2, '0')

// The date is the user's own, not the UTC one of toISOString().
function fileName(date: Date): string {
  const day = `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
  return `vellichor-bookmarks-${day}.html`
}

// The API requires the session cookie, so trigger download via fetch + blob.
function save(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
  // Some browsers read the URL after click() has returned.
  setTimeout(() => URL.revokeObjectURL(url), 60_000)
}

/**
 * Downloads the bookmarks of the signed-in user. Keep it mounted when signed
 * out: a refused session signs the user out, and the reason is shown here.
 */
export function ExportButton() {
  const { auth } = useAuth()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<ApiError>()
  const prevUserIdRef = useRef<string | undefined>(auth.status === 'signed-in' ? auth.user.id : undefined)

  // Clear stale errors when switching to a newly signed-in session, while
  // preserving a 401 session-expired error when transitioning to anonymous.
  useEffect(() => {
    const currentUserId = auth.status === 'signed-in' ? auth.user.id : undefined
    if (currentUserId && currentUserId !== prevUserIdRef.current) {
      setError(undefined)
    }
    prevUserIdRef.current = currentUserId
  }, [auth])

  async function handleClick() {
    setError(undefined)
    setPending(true)
    const sentEpoch = getSessionEpoch()
    try {
      save(await exportBookmarks(), fileName(new Date()))
    } catch (caught) {
      const failure = caught instanceof ApiError ? caught : new ApiError(0, 'Export failed', { cause: caught })
      // Ignore failures from an earlier session generation unless it is a 401.
      if (getSessionEpoch() !== sentEpoch && failure.status !== 401) return
      setError(
        failure.status === 401 ? new ApiError(401, 'Your session has expired. Sign in again to export.') : failure,
      )
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="relative">
      {auth.status === 'signed-in' && (
        <button
          type="button"
          disabled={pending}
          onClick={() => void handleClick()}
          className="rounded border border-gray-300 px-3 py-1 text-sm hover:bg-gray-50 disabled:opacity-50"
        >
          {pending ? 'Exporting…' : 'Export as HTML'}
        </button>
      )}
      {error && (
        <div className="absolute top-full right-0 z-10 mt-2 flex w-max max-w-xs items-start gap-1">
          <ErrorNotice error={error} onRetry={error.status === 401 ? undefined : () => void handleClick()} />
          <button
            type="button"
            aria-label="Dismiss"
            onClick={() => setError(undefined)}
            className="rounded border border-gray-300 bg-white px-2 py-1 text-sm hover:bg-gray-50"
          >
            ×
          </button>
        </div>
      )}
    </div>
  )
}
