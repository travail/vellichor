import { useAuth } from '../auth/auth-context'

export function PublicHint() {
  const { auth } = useAuth()
  if (auth.status !== 'signed-in') return null
  const path = `/@${encodeURIComponent(auth.user.name)}`
  return (
    <p className="mt-1 text-sm text-ink-muted">
      Anyone can see your public bookmarks, without their memos, at{' '}
      {/* Opens a new tab, so that following it does not discard unsaved input. */}
      <a href={path} target="_blank" rel="noreferrer" className="break-all underline">
        {window.location.origin + path}
      </a>
    </p>
  )
}
