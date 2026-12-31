import { isRouteErrorResponse, Link, useRouteError } from 'react-router'
import { secondaryButtonClass } from '../components/ui'

export function ErrorPage() {
  const error = useRouteError()
  const detail = isRouteErrorResponse(error)
    ? `${error.status} ${error.statusText || 'Error'}`.trim()
    : undefined

  return (
    <div role="alert" className="space-y-4">
      <div className="space-y-1">
        <p className="text-danger-text">Something went wrong.</p>
        {detail && <p className="text-sm text-ink-muted">{detail}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-4">
        <button type="button" onClick={() => window.location.reload()} className={secondaryButtonClass}>
          Retry
        </button>
        <Link to="/" className="text-sm text-ink underline">
          Back to bookmarks
        </Link>
      </div>
    </div>
  )
}
