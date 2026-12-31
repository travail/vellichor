import { createContext, useContext } from 'react'
import type { ApiError, User } from '../api/client'

export type AuthState =
  | { status: 'anonymous'; skipReturnPath?: boolean }
  | { status: 'loading' }
  | { status: 'signed-in'; user: User }
  | { status: 'error'; error: ApiError }

export interface AuthContextValue {
  auth: AuthState
  /** Stores the signed-in user returned by sign-in, sign-up or the Google callback. */
  signIn: (user: User) => void
  /** Updates the signed-in user metadata without advancing the session epoch. */
  updateUser: (user: User) => void
  /** Clears local session state without calling POST /api/auth/logout. */
  clearSession: () => void
  /** Calls POST /api/auth/logout and clears local session state. */
  signOut: () => Promise<void>
  /** Loads the signed-in user again after an error. */
  retry: () => void
}

/**
 * Router state that RequireSession passes to /signin. from is
 * pathname + search + hash; without it, go to "/" after signing in.
 */
export type SignInState = { from?: string }

export const AuthContext = createContext<AuthContextValue | undefined>(undefined)

export function useAuth(): AuthContextValue {
  const value = useContext(AuthContext)
  if (!value) throw new Error('useAuth must be used within an AuthProvider')
  return value
}
