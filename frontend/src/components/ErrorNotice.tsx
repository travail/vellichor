import type { ApiError } from '../api/client'

/** Shows an API error. Only error.message is shown, never error.detail. */
export function ErrorNotice({ error, onRetry }: { error: ApiError; onRetry?: () => void }) {
  return (
    <div role="alert" className="flex items-center gap-3 rounded border border-red-200 bg-red-50 px-4 py-2">
      <p className="text-sm text-red-700">{error.message}</p>
      {onRetry && (
        <button
          type="button"
          onClick={onRetry}
          className="rounded border border-gray-300 bg-white px-3 py-1 text-sm hover:bg-gray-50"
        >
          Retry
        </button>
      )}
    </div>
  )
}
