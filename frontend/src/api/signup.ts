// The sign-up operations. None of them requires a session.
import { apiFetch, type Schemas } from './client'

/** Always answers 204 for valid emails (existing emails included) to prevent enumeration. */
export function startSignUp(input: Schemas['SignUpInput']): Promise<void> {
  return apiFetch<void>('/signup', { method: 'POST', json: input })
}

/** Answers 400 when the token is unknown or has expired. */
export function verifySignUpToken(token: string, signal?: AbortSignal): Promise<Schemas['VerifyEmailResult']> {
  return apiFetch<Schemas['VerifyEmailResult']>(`/signup/verify/${encodeURIComponent(token)}`, { signal })
}

export function completeSignUp(input: Schemas['CompleteSignUpInput']): Promise<Schemas['User']> {
  return apiFetch<Schemas['User']>('/signup/complete', { method: 'POST', json: input })
}
