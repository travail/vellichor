import type { ReactNode } from 'react'
import type { ApiError } from '../api/client'

/** Shows an API error message with optional retry button or custom action. */
export function ErrorNotice({ error, onRetry, action }: { error: ApiError; onRetry?: () => void; action?: ReactNode }) {
  return (
    <div
      role="alert"
      className="flex flex-wrap items-center gap-3 rounded border border-danger-line bg-danger-surface px-4 py-2"
    >
      <p className="text-sm text-danger-text">{error.message}</p>
      {action}
      {onRetry && (
        <button
          type="button"
          onClick={onRetry}
          className="rounded border border-line-strong bg-surface px-3 py-1 text-sm text-ink hover:bg-surface-subtle"
        >
          Retry
        </button>
      )}
    </div>
  )
}
