import { Link, Outlet, useNavigate } from 'react-router'
import { useAuth } from '../auth/auth-context'
import { ExportButton } from '../components/ExportButton'

export function RootLayout() {
  const { auth, signOut } = useAuth()
  const navigate = useNavigate()

  async function handleSignOut() {
    await signOut()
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
          ) : auth.status === 'signed-in' ? (
            <div className="flex items-center gap-4">
              <Link to="/settings" className="text-sm text-gray-600 hover:underline">
                {auth.user.name}
              </Link>
              <button
                type="button"
                onClick={() => void handleSignOut()}
                className="rounded border border-gray-300 px-3 py-1 text-sm hover:bg-gray-50"
              >
                Sign out
              </button>
            </div>
          ) : null}
        </div>
      </header>
      <main className="mx-auto max-w-3xl p-6">
        <Outlet />
      </main>
    </div>
  )
}
