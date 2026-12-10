import { useCallback, useEffect, useState, useSyncExternalStore, type ReactNode } from 'react'
import { ApiError, getMe, type User } from '../api/client'
import { AuthContext, type AuthState } from './auth-context'
import { clearToken, getToken, setToken, subscribeToken } from './tokenStore'

// The result is kept with the token it was loaded with, so that a user loaded
// for a previous token is never shown.
type Loaded = { token: string } & ({ user: User } | { error: ApiError })

function toState(token: string | null, loaded: Loaded | undefined): AuthState {
  if (!token) return { status: 'anonymous' }
  if (loaded?.token !== token) return { status: 'loading' }
  if ('user' in loaded) return { status: 'signed-in', user: loaded.user }
  return { status: 'error', error: loaded.error }
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const token = useSyncExternalStore(subscribeToken, getToken)
  const [loaded, setLoaded] = useState<Loaded>()
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (!token) return
    const controller = new AbortController()
    getMe(controller.signal)
      .then((user) => {
        if (!controller.signal.aborted) setLoaded({ token, user })
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return
        // A 401 has already dropped the token, so the state is anonymous.
        const apiError =
          error instanceof ApiError ? error : new ApiError(0, 'Cannot read the response', String(error))
        setLoaded({ token, error: apiError })
      })
    return () => controller.abort()
  }, [token, attempt])

  const retry = useCallback(() => {
    setLoaded(undefined)
    setAttempt((n) => n + 1)
  }, [])

  return (
    <AuthContext.Provider value={{ auth: toState(token, loaded), signIn: setToken, signOut: clearToken, retry }}>
      {children}
    </AuthContext.Provider>
  )
}
