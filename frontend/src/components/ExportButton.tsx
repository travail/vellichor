import { useEffect, useState } from 'react'
import { ApiError } from '../api/client'
import { exportBookmarks } from '../api/export'
import { useAuth } from '../auth/auth-context'
import { subscribeToken } from '../auth/tokenStore'
import { ErrorNotice } from './ErrorNotice'

const pad = (n: number) => String(n).padStart(2, '0')

// The date is the user's own, not the UTC one of toISOString().
function fileName(date: Date): string {
  const day = `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
  return `vellichor-bookmarks-${day}.html`
}

// The API wants a token, so a plain link cannot download the file.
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
 * out: a refused token signs the user out, and the reason is shown here.
 */
export function ExportButton() {
  const { auth } = useAuth()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<ApiError>()

  // An error belongs to the session it happened in. The client drops a refused
  // token before the request fails, so that 401 is not cleared by this.
  useEffect(() => subscribeToken(() => setError(undefined)), [])

  async function handleClick() {
    setError(undefined)
    setPending(true)
    try {
      save(await exportBookmarks(), fileName(new Date()))
    } catch (caught) {
      const failure = caught instanceof ApiError ? caught : new ApiError(0, 'Export failed', String(caught))
      setError(
        failure.status === 401 ? new ApiError(401, 'Your session has expired. Sign in again to export.') : failure,
      )
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="relative">
      {auth.status !== 'anonymous' && (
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
        <div className="absolute top-full right-0 z-10 mt-2 w-max max-w-xs">
          <ErrorNotice error={error} onRetry={error.status === 401 ? undefined : () => void handleClick()} />
        </div>
      )}
    </div>
  )
}
