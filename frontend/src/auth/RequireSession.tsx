import { Navigate, Outlet, useLocation } from 'react-router'
import { ErrorNotice } from '../components/ErrorNotice'
import { useAuth, type SignInState } from './auth-context'

/** Layout route for the pages that need a signed-in user. */
export function RequireSession() {
  const { auth, retry } = useAuth()
  const { pathname, search, hash } = useLocation()

  switch (auth.status) {
    case 'anonymous': {
      const state: SignInState | undefined = auth.skipReturnPath ? undefined : { from: pathname + search + hash }
      return <Navigate to="/signin" replace state={state} />
    }
    case 'loading':
      return <p className="text-gray-500">Loading…</p>
    case 'error':
      return <ErrorNotice error={auth.error} onRetry={retry} />
    case 'signed-in':
      return <Outlet />
  }
}
