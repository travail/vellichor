import { apiFetch, type Schemas, type User } from './client'

export type Account = Schemas['Account']
export type Session = Schemas['Session']
export type SessionList = Schemas['SessionList']

export function getMyAccount(signal?: AbortSignal): Promise<Account> {
  return apiFetch<Account>('/users/me/account', { signal })
}

export function updateUsername(input: Schemas['UpdateUsernameInput']): Promise<User> {
  return apiFetch<User>('/users/me', { method: 'PATCH', json: input })
}

export function deleteAccount(input: Schemas['DeleteAccountInput']): Promise<void> {
  return apiFetch<void>('/users/me', { method: 'DELETE', json: input })
}

export function requestEmailChange(input: Schemas['EmailChangeRequestInput']): Promise<void> {
  return apiFetch<void>('/users/me/email-change', { method: 'POST', json: input })
}

export function confirmEmailChange(input: Schemas['EmailChangeConfirmInput']): Promise<void> {
  return apiFetch<void>('/users/me/email-change/confirm', { method: 'POST', json: input })
}

export function requestPasswordReset(input: Schemas['PasswordResetRequestInput']): Promise<void> {
  return apiFetch<void>('/auth/password-reset', { method: 'POST', json: input })
}

export function confirmPasswordReset(input: Schemas['PasswordResetConfirmInput']): Promise<void> {
  return apiFetch<void>('/auth/password-reset/confirm', { method: 'POST', json: input })
}

export function linkGoogle(input: Schemas['GoogleCallbackInput']): Promise<Account> {
  return apiFetch<Account>('/users/me/google/link', { method: 'POST', json: input })
}

export function unlinkGoogle(input: Schemas['DeleteGoogleLinkInput']): Promise<void> {
  return apiFetch<void>('/users/me/google', { method: 'DELETE', json: input })
}

export function setPassword(input: Schemas['SetPasswordInput']): Promise<void> {
  return apiFetch<void>('/users/me/password', { method: 'PUT', json: input })
}

export function listSessions(signal?: AbortSignal): Promise<SessionList> {
  return apiFetch<SessionList>('/users/me/sessions', { signal })
}

export function revokeSession(id: string): Promise<void> {
  return apiFetch<void>(`/users/me/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export function revokeOtherSessions(): Promise<void> {
  return apiFetch<void>('/users/me/sessions', { method: 'DELETE' })
}
