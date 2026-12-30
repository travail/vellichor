// The sign-in and session operations. None of them requires an active access cookie.
import { apiFetch, type Schemas } from './client'

export function signInWithPassword(input: Schemas['SignInInput']): Promise<Schemas['User']> {
  return apiFetch<Schemas['User']>('/signin', { method: 'POST', json: input })
}

export function logoutSession(): Promise<void> {
  return apiFetch<void>('/auth/logout', { method: 'POST' })
}

/** Answers 501 when the server has no Google settings. */
export function getGoogleAuthUrl(): Promise<Schemas['AuthUrl']> {
  return apiFetch<Schemas['AuthUrl']>('/auth/google')
}

export function completeGoogleSignIn(input: Schemas['GoogleCallbackInput']): Promise<Schemas['User']> {
  return apiFetch<Schemas['User']>('/auth/google/callback', { method: 'POST', json: input })
}
