import { useEffect, useRef, useState } from 'react'
import { ApiError, getSessionEpoch } from '../api/client'
import { exportBookmarks } from '../api/export'
import { useAuth } from '../auth/auth-context'
import { useToast } from './toast-context'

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
 * out: a refused session signs the user out, and the reason is shown via toast.
 */
export function ExportButton() {
  const { auth } = useAuth()
  const { showToast, dismissToast } = useToast()
  const [pending, setPending] = useState(false)
  const errorToastIdRef = useRef<number | undefined>(undefined)
  const prevUserIdRef = useRef<string | undefined>(auth.status === 'signed-in' ? auth.user.id : undefined)

  // Clear stale errors when switching to a newly signed-in session, while
  // preserving a 401 session-expired toast when transitioning to anonymous.
  useEffect(() => {
    const currentUserId = auth.status === 'signed-in' ? auth.user.id : undefined
    if (currentUserId && currentUserId !== prevUserIdRef.current && errorToastIdRef.current !== undefined) {
      dismissToast(errorToastIdRef.current)
      errorToastIdRef.current = undefined
    }
    prevUserIdRef.current = currentUserId
  }, [auth, dismissToast])

  async function handleClick() {
    if (errorToastIdRef.current !== undefined) {
      dismissToast(errorToastIdRef.current)
      errorToastIdRef.current = undefined
    }
    setPending(true)
    const sentEpoch = getSessionEpoch()
    try {
      save(await exportBookmarks(), fileName(new Date()))
    } catch (caught) {
      const failure = caught instanceof ApiError ? caught : new ApiError(0, 'Export failed', { cause: caught })
      // Ignore failures from an earlier session generation unless it is a 401.
      if (getSessionEpoch() !== sentEpoch && failure.status !== 401) return
      const isUnauthorized = failure.status === 401
      const message = isUnauthorized ? 'Your session has expired. Sign in again to export.' : failure.message
      errorToastIdRef.current = showToast(message, 'error', {
        persist: true,
        action: isUnauthorized ? undefined : { label: 'Retry', onClick: () => void handleClick() },
      })
    } finally {
      setPending(false)
    }
  }

  if (auth.status !== 'signed-in') return null

  return (
    <button
      type="button"
      disabled={pending}
      onClick={() => void handleClick()}
      className="rounded border border-line-strong bg-surface px-3 py-1 text-sm text-ink hover:bg-surface-subtle disabled:opacity-50"
    >
      {pending ? 'Exporting…' : 'Export as HTML'}
    </button>
  )
}
