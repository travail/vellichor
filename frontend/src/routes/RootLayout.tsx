import { flushSync } from 'react-dom'
import { Link, Outlet, useNavigate } from 'react-router'
import { useAuth } from '../auth/auth-context'
import { ExportButton } from '../components/ExportButton'

export function RootLayout() {
  const { auth, signOut } = useAuth()
  const navigate = useNavigate()

  function handleSignOut() {
    // On a protected page, dropping the token makes RequireSession redirect with
    // the page to come back to. Let that happen first, then replace it, so that
    // the next person to sign in is not sent to this page.
    flushSync(signOut)
    void navigate('/signin', { replace: true })
  }

  return (
    <div className="min-h-screen">
      <header className="flex items-center justify-between border-b border-gray-200 px-6 py-4">
        <Link to="/" className="font-semibold hover:underline">
          vellichor
        </Link>
        <div className="flex items-center gap-4">
          <ExportButton />
          {auth.status === 'anonymous' ? (
            <Link to="/signin" className="text-sm hover:underline">
              Sign in
            </Link>
          ) : (
            <div className="flex items-center gap-4">
              {auth.status === 'signed-in' && <span className="text-sm text-gray-600">{auth.user.name}</span>}
              <button
                type="button"
                onClick={handleSignOut}
                className="rounded border border-gray-300 px-3 py-1 text-sm hover:bg-gray-50"
              >
                Sign out
              </button>
            </div>
          )}
        </div>
      </header>
      <main className="mx-auto max-w-3xl p-6">
        <Outlet />
      </main>
    </div>
  )
}
