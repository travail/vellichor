// The shared part of the API client. Put the functions of one feature in their
// own file next to this one (for example api/bookmarks.ts).
import type { components } from '../types/api'

export type Schemas = components['schemas']
export type User = Schemas['User']

export type ApiErrorOptions = {
  code?: string
  requestId?: string
  existingBookmarkId?: string
  cause?: unknown
}

/** Thrown for any non-2xx response, and with status 0 for a network failure. */
export class ApiError extends Error {
  readonly status: number
  readonly code?: string
  readonly requestId?: string
  readonly existingBookmarkId?: string

  constructor(status: number, message: string, options: ApiErrorOptions = {}) {
    super(message, options.cause !== undefined ? { cause: options.cause } : undefined)
    this.name = 'ApiError'
    this.status = status
    this.code = options.code
    this.requestId = options.requestId
    this.existingBookmarkId = options.existingBookmarkId
  }
}

export type RequestOptions = RequestInit & {
  /** Sent as a JSON body. */
  json?: unknown
}

const PATHS_WITHOUT_REFRESH = new Set([
  '/signin',
  '/auth/refresh',
  '/auth/logout',
  '/auth/google/callback',
  '/auth/password-reset',
  '/auth/password-reset/confirm',
  '/signup',
  '/signup/complete',
])

function shouldAttemptRefresh(path: string): boolean {
  if (PATHS_WITHOUT_REFRESH.has(path)) return false
  if (path.startsWith('/signup/verify/')) return false
  return true
}

type UnauthenticatedListener = () => void

let onUnauthenticated: UnauthenticatedListener | null = null
let sessionEpoch = 0
let refreshInFlight: Promise<boolean> | null = null

/** Registers a listener invoked when a token refresh returns 401. */
export function setOnUnauthenticated(listener: UnauthenticatedListener | null): void {
  onUnauthenticated = listener
}

/** Advances the session generation so stale in-flight refresh failures are ignored. */
export function advanceSessionEpoch(): number {
  sessionEpoch += 1
  refreshInFlight = null
  return sessionEpoch
}

/** Returns the current session generation counter. */
export function getSessionEpoch(): number {
  return sessionEpoch
}

// All API errors use the unified Error schema ({message, code?, requestId?}),
// and POST /bookmarks 409 responses may include existingBookmarkId.
async function toApiError(response: Response): Promise<ApiError> {
  let message = `Request failed with status ${response.status}`
  let code: string | undefined
  let requestId = response.headers.get('X-Request-ID') ?? undefined
  let existingBookmarkId: string | undefined
  try {
    const body = (await response.json()) as {
      message?: string
      code?: string
      requestId?: string
      existingBookmarkId?: unknown
    }
    if (body.message) message = body.message
    if (body.code) code = body.code
    if (body.requestId) requestId = body.requestId
    if (typeof body.existingBookmarkId === 'string' && body.existingBookmarkId.length > 0) {
      existingBookmarkId = body.existingBookmarkId
    }
  } catch {
    // Not a JSON body; the status is all there is.
  }
  return new ApiError(response.status, message, { code, requestId, existingBookmarkId })
}

async function performRefresh(): Promise<boolean> {
  const startedEpoch = sessionEpoch
  // Intentionally do not pass any caller AbortSignal to the shared refresh call.
  const response = await doFetch('/auth/refresh', { method: 'POST' })
  if (response.ok) return true
  if (response.status === 401) {
    if (sessionEpoch === startedEpoch) {
      onUnauthenticated?.()
    }
    return false
  }
  throw await toApiError(response)
}

function refreshSessionSingleFlight(): Promise<boolean> {
  if (!refreshInFlight) {
    const current = performRefresh().finally(() => {
      if (refreshInFlight === current) {
        refreshInFlight = null
      }
    })
    refreshInFlight = current
  }
  return refreshInFlight
}

async function doFetch(path: string, init: RequestInit): Promise<Response> {
  try {
    return await fetch(`/api${path}`, { ...init, credentials: 'same-origin' })
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') throw error
    throw new ApiError(0, 'Cannot reach the server', { cause: error })
  }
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
  const startedEpoch = sessionEpoch
  const requestInit: RequestInit = { ...init, headers }

  const response = await doFetch(path, requestInit)
  if (response.ok) return response

  if (response.status === 401 && shouldAttemptRefresh(path)) {
    const refreshed = await refreshSessionSingleFlight()
    if (refreshed) {
      const retried = await doFetch(path, requestInit)
      if (retried.ok) return retried
      if (retried.status === 401 && sessionEpoch === startedEpoch) {
        onUnauthenticated?.()
      }
      throw await toApiError(retried)
    }
  }

  throw await toApiError(response)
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
