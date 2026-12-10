// The sign-up operations. None of them needs a token.
import { apiFetch, type Schemas } from './client'

/** Answers 204, or 409 when the email address already has an account. */
export function startSignUp(input: Schemas['SignUpInput']): Promise<void> {
  return apiFetch<void>('/signup', { method: 'POST', json: input })
}

/** Answers 400 when the token is unknown or has expired. */
export function verifySignUpToken(token: string, signal?: AbortSignal): Promise<Schemas['VerifyEmailResult']> {
  return apiFetch<Schemas['VerifyEmailResult']>(`/signup/verify/${encodeURIComponent(token)}`, { signal })
}

export function completeSignUp(input: Schemas['CompleteSignUpInput']): Promise<Schemas['AuthToken']> {
  return apiFetch<Schemas['AuthToken']>('/signup/complete', { method: 'POST', json: input })
}
