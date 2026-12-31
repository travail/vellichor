import { apiFetch, type Schemas } from './client'

export type APIToken = Schemas['APIToken']
export type APITokenList = Schemas['APITokenList']
export type APITokenScope = Schemas['APITokenScope']
export type CreateAPITokenInput = Schemas['CreateAPITokenInput']
export type CreateAPITokenResponse = Schemas['CreateAPITokenResponse']

export function listAPITokens(signal?: AbortSignal): Promise<APITokenList> {
  return apiFetch<APITokenList>('/tokens', { signal })
}

export function createAPIToken(input: CreateAPITokenInput): Promise<CreateAPITokenResponse> {
  return apiFetch<CreateAPITokenResponse>('/tokens', { method: 'POST', json: input })
}

export function revokeAPIToken(id: string): Promise<void> {
  return apiFetch<void>(`/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' })
}
