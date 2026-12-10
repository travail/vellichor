// The sign-in operations. None of them needs a token.
import { apiFetch, type Schemas } from './client'

export function signInWithPassword(input: Schemas['SignInInput']): Promise<Schemas['AuthToken']> {
  return apiFetch<Schemas['AuthToken']>('/signin', { method: 'POST', json: input })
}

/** Answers 501 when the server has no Google settings. */
export function getGoogleAuthUrl(): Promise<Schemas['AuthUrl']> {
  return apiFetch<Schemas['AuthUrl']>('/auth/google')
}

export function completeGoogleSignIn(input: Schemas['GoogleCallbackInput']): Promise<Schemas['AuthToken']> {
  return apiFetch<Schemas['AuthToken']>('/auth/google/callback', { method: 'POST', json: input })
}
