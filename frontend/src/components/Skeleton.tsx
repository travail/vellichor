export function PageSkeleton() {
  return (
    <div role="status" aria-label="Loading…" className="space-y-4 animate-pulse">
      <span className="sr-only">Loading…</span>
      <div className="h-7 w-40 rounded bg-surface-muted" />
      <div className="space-y-2">
        <div className="h-4 w-full rounded bg-surface-muted" />
        <div className="h-4 w-5/6 rounded bg-surface-muted" />
        <div className="h-4 w-2/3 rounded bg-surface-muted" />
      </div>
    </div>
  )
}

export function BookmarkListSkeleton({ count = 3 }: { count?: number }) {
  return (
    <div role="status" aria-label="Loading…" className="divide-y divide-line animate-pulse">
      <span className="sr-only">Loading…</span>
      {Array.from({ length: count }, (_, index) => (
        <div key={index} className="space-y-2 py-4">
          <div className="h-5 w-2/3 rounded bg-surface-muted" />
          <div className="h-3 w-1/2 rounded bg-surface-muted" />
          <div className="h-4 w-full rounded bg-surface-muted" />
        </div>
      ))}
    </div>
  )
}

export function BookmarkDetailSkeleton() {
  return (
    <div role="status" aria-label="Loading…" className="space-y-4 animate-pulse">
      <span className="sr-only">Loading…</span>
      <div className="space-y-2">
        <div className="h-6 w-3/4 rounded bg-surface-muted" />
        <div className="h-4 w-1/2 rounded bg-surface-muted" />
      </div>
      <div className="space-y-3">
        <div className="h-9 w-full rounded bg-surface-muted" />
        <div className="h-20 w-full rounded bg-surface-muted" />
        <div className="h-9 w-32 rounded bg-surface-muted" />
      </div>
    </div>
  )
}
