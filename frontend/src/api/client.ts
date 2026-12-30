// The shared part of the API client. Put the functions of one feature in their
// own file next to this one (for example api/bookmarks.ts).
import { clearToken, getToken } from '../auth/tokenStore'
import type { components } from '../types/api'

export type Schemas = components['schemas']
export type User = Schemas['User']

export type ApiErrorOptions = {
  code?: string
  requestId?: string
  cause?: unknown
}

/** Thrown for any non-2xx response, and with status 0 for a network failure. */
export class ApiError extends Error {
  readonly status: number
  readonly code?: string
  readonly requestId?: string

  constructor(status: number, message: string, options: ApiErrorOptions = {}) {
    super(message, options.cause !== undefined ? { cause: options.cause } : undefined)
    this.name = 'ApiError'
    this.status = status
    this.code = options.code
    this.requestId = options.requestId
  }
}

export type RequestOptions = RequestInit & {
  /** Sent as a JSON body. */
  json?: unknown
}

// POST /signin answers 401 for a wrong password. Sending the stored token with
// it would make that look like an expired session and sign the user out.
const PATHS_WITHOUT_TOKEN = new Set(['/signin'])

// All API errors use the unified Error schema ({message, code?, requestId?}).
async function toApiError(response: Response): Promise<ApiError> {
  let message = `Request failed with status ${response.status}`
  let code: string | undefined
  let requestId = response.headers.get('X-Request-ID') ?? undefined
  try {
    const body = (await response.json()) as { message?: string; code?: string; requestId?: string }
    if (body.message) message = body.message
    if (body.code) code = body.code
    if (body.requestId) requestId = body.requestId
  } catch {
    // Not a JSON body; the status is all there is.
  }
  return new ApiError(response.status, message, { code, requestId })
}

/**
 * Calls the API and returns the response, for bodies that are not JSON. The
 * path is the one in spec/openapi.yaml, without the /api prefix.
 */
export async function apiRequest(path: string, options: RequestOptions = {}): Promise<Response> {
  const { json, headers: givenHeaders, ...init } = options
  const headers = new Headers(givenHeaders)
  if (json !== undefined) {
    headers.set('Content-Type', 'application/json')
    init.body = JSON.stringify(json)
  }
  const token = PATHS_WITHOUT_TOKEN.has(path) ? null : getToken()
  if (token) headers.set('Authorization', `Bearer ${token}`)

  let response: Response
  try {
    response = await fetch(`/api${path}`, { ...init, headers })
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') throw error
    throw new ApiError(0, 'Cannot reach the server', { cause: error })
  }

  if (!response.ok) {
    // A late 401 for an older token must not drop a newer one.
    if (response.status === 401 && token && getToken() === token) clearToken()
    throw await toApiError(response)
  }
  return response
}

/** Calls the API and returns the parsed JSON body, or undefined for 204. */
export async function apiFetch<T>(path: string, options?: RequestOptions): Promise<T> {
  const response = await apiRequest(path, options)
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

export function getMe(signal?: AbortSignal): Promise<User> {
  return apiFetch<User>('/users/me', { signal })
}
