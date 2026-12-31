import { Suspense, useEffect } from 'react'
import { Link, NavLink, Outlet, useLocation, useMatches, useNavigate } from 'react-router'
import { useAuth } from '../auth/auth-context'
import { ExportButton } from '../components/ExportButton'
import { PageSkeleton } from '../components/Skeleton'
import { formatDocumentTitle } from '../components/useDocumentTitle'

export interface RouteHandle {
  title?: string
}

function useRouteTitle(): string | undefined {
  const matches = useMatches()
  for (let index = matches.length - 1; index >= 0; index -= 1) {
    const handle = matches[index].handle as RouteHandle | undefined
    if (handle?.title) return handle.title
  }
  return undefined
}

export function RootLayout() {
  const { auth, signOut } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const routeTitle = useRouteTitle()

  useEffect(() => {
    if (routeTitle !== undefined) {
      document.title = formatDocumentTitle(routeTitle)
    }
  }, [routeTitle])

  async function handleSignOut() {
    await signOut()
    void navigate('/signin', { replace: true })
  }

  return (
    <div className="min-h-screen bg-surface text-ink">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded focus:bg-accent focus:px-3 focus:py-2 focus:text-sm focus:text-accent-ink"
      >
        Skip to main content
      </a>
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-4 py-3 sm:px-6 sm:py-4">
        <Link to="/" className="font-semibold text-ink hover:underline">
          vellichor
        </Link>
        <nav aria-label="Primary" className="flex flex-wrap items-center gap-3 sm:gap-4">
          <ExportButton />
          {auth.status === 'anonymous' ? (
            <NavLink to="/signin" className="text-sm text-ink hover:underline aria-[current=page]:font-semibold">
              Sign in
            </NavLink>
          ) : auth.status === 'signed-in' ? (
            <div className="flex flex-wrap items-center gap-3 sm:gap-4">
              <NavLink
                to="/tags"
                className="text-sm text-ink-muted hover:text-ink hover:underline aria-[current=page]:font-semibold aria-[current=page]:text-ink"
              >
                Tags
              </NavLink>
              <NavLink
                to="/settings"
                className="text-sm text-ink-muted hover:text-ink hover:underline aria-[current=page]:font-semibold aria-[current=page]:text-ink"
              >
                {auth.user.name}
              </NavLink>
              <button
                type="button"
                onClick={() => void handleSignOut()}
                className="rounded border border-line-strong bg-surface px-3 py-1 text-sm text-ink hover:bg-surface-subtle"
              >
                Sign out
              </button>
            </div>
          ) : null}
        </nav>
      </header>
      <main id="main-content" tabIndex={-1} className="mx-auto max-w-3xl p-4 sm:p-6">
        <Suspense key={location.pathname} fallback={<PageSkeleton />}>
          <Outlet />
        </Suspense>
      </main>
    </div>
  )
}
