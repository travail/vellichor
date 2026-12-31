import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { asApiError } from '../api/asApiError'
import { logoutSession } from '../api/auth'
import { advanceSessionEpoch, getMe, getSessionEpoch, setOnUnauthenticated, type User } from '../api/client'
import { queryClient } from '../api/queryClient'
import { AuthContext, type AuthState } from './auth-context'

export function AuthProvider({ children }: { children: ReactNode }) {
  const [auth, setAuth] = useState<AuthState>({ status: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    setOnUnauthenticated(() => {
      advanceSessionEpoch()
      void queryClient.cancelQueries()
      queryClient.clear()
      setAuth({ status: 'anonymous' })
    })
    return () => setOnUnauthenticated(null)
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    const startedEpoch = getSessionEpoch()
    getMe(controller.signal)
      .then((user) => {
        if (controller.signal.aborted || getSessionEpoch() !== startedEpoch) return
        setAuth({ status: 'signed-in', user })
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted || getSessionEpoch() !== startedEpoch) return
        const apiError = asApiError(error)
        if (apiError.status === 401) {
          setAuth({ status: 'anonymous' })
          return
        }
        setAuth({ status: 'error', error: apiError })
      })
    return () => controller.abort()
  }, [attempt])

  const signIn = useCallback((user: User) => {
    advanceSessionEpoch()
    void queryClient.cancelQueries()
    queryClient.clear()
    setAuth({ status: 'signed-in', user })
  }, [])

  const updateUser = useCallback((user: User) => {
    setAuth({ status: 'signed-in', user })
  }, [])

  const clearSession = useCallback(() => {
    advanceSessionEpoch()
    void queryClient.cancelQueries()
    queryClient.clear()
    flushSync(() => {
      setAuth({ status: 'anonymous', skipReturnPath: true })
    })
  }, [])

  const signOut = useCallback(async () => {
    advanceSessionEpoch()
    void queryClient.cancelQueries()
    queryClient.clear()
    try {
      await logoutSession()
    } catch {
      // Transition to anonymous even if the logout request fails.
    }
    flushSync(() => {
      setAuth({ status: 'anonymous' })
    })
  }, [])

  const retry = useCallback(() => {
    setAuth({ status: 'loading' })
    setAttempt((n) => n + 1)
  }, [])

  return (
    <AuthContext.Provider value={{ auth, signIn, updateUser, clearSession, signOut, retry }}>
      {children}
    </AuthContext.Provider>
  )
}
