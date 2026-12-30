import { describe, expect, it, vi } from 'vitest'
import { getToken, setToken } from '../auth/tokenStore'
import { ApiError, apiFetch, apiRequest } from './client'

function stubFetch(response: Response) {
  const fetchMock = vi.fn().mockResolvedValue(response)
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function sentHeaders(fetchMock: ReturnType<typeof stubFetch>): Headers {
  return (fetchMock.mock.calls[0][1] as RequestInit).headers as Headers
}

async function failure(promise: Promise<unknown>): Promise<ApiError> {
  const error = await promise.then(
    () => undefined,
    (e: unknown) => e,
  )
  expect(error).toBeInstanceOf(ApiError)
  return error as ApiError
}

describe('apiFetch', () => {
  it('prefixes /api, attaches the token and sends json', async () => {
    setToken('t1')
    const fetchMock = stubFetch(Response.json({ ok: true }))

    await expect(apiFetch('/bookmarks', { method: 'POST', json: { url: 'u' } })).resolves.toEqual({ ok: true })

    expect(fetchMock.mock.calls[0][0]).toBe('/api/bookmarks')
    expect(fetchMock.mock.calls[0][1]).toMatchObject({ method: 'POST', body: '{"url":"u"}' })
    expect(sentHeaders(fetchMock).get('Authorization')).toBe('Bearer t1')
    expect(sentHeaders(fetchMock).get('Content-Type')).toBe('application/json')
  })

  it('returns undefined for 204', async () => {
    stubFetch(new Response(null, { status: 204 }))

    await expect(apiFetch('/bookmarks/1', { method: 'DELETE' })).resolves.toBeUndefined()
  })

  it('takes message from the body', async () => {
    stubFetch(Response.json({ message: 'URL already bookmarked' }, { status: 409 }))

    const error = await failure(apiFetch('/bookmarks'))

    expect(error).toMatchObject({ status: 409, message: 'URL already bookmarked' })
  })

  it('reads message, code, and requestId from the unified error body', async () => {
    stubFetch(
      Response.json(
        { message: 'invalid email', code: 'invalid_request', requestId: 'req-123' },
        { status: 400, headers: { 'X-Request-ID': 'req-header' } },
      ),
    )

    const error = await failure(apiFetch('/bookmarks'))

    expect(error).toMatchObject({
      status: 400,
      message: 'invalid email',
      code: 'invalid_request',
      requestId: 'req-123',
    })
  })

  it('falls back to X-Request-ID header when body omits requestId', async () => {
    stubFetch(
      Response.json(
        { message: 'url already bookmarked' },
        { status: 409, headers: { 'X-Request-ID': 'req-header' } },
      ),
    )

    const error = await failure(apiFetch('/bookmarks'))

    expect(error).toMatchObject({
      status: 409,
      message: 'url already bookmarked',
      requestId: 'req-header',
    })
  })

  it('reports a network failure with status 0', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('failed to fetch')))

    await expect(failure(apiFetch('/tags'))).resolves.toMatchObject({ status: 0 })
  })

  it('passes an abort through', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new DOMException('aborted', 'AbortError')))

    await expect(apiRequest('/tags')).rejects.toMatchObject({ name: 'AbortError' })
  })
})

describe('401 handling', () => {
  it('drops the token that was refused', async () => {
    setToken('t1')
    stubFetch(Response.json({ message: 'unauthorized', code: 'unauthorized' }, { status: 401 }))

    await failure(apiFetch('/users/me'))

    expect(getToken()).toBeNull()
  })

  it('keeps a token stored after the request was sent', async () => {
    setToken('old')
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(async () => {
        setToken('new')
        return new Response(null, { status: 401 })
      }),
    )

    await failure(apiFetch('/users/me'))

    expect(getToken()).toBe('new')
  })

  it('neither sends nor drops the token on /signin', async () => {
    setToken('t1')
    const fetchMock = stubFetch(Response.json({ message: 'invalid email or password' }, { status: 401 }))

    await failure(apiFetch('/signin', { method: 'POST', json: {} }))

    expect(sentHeaders(fetchMock).has('Authorization')).toBe(false)
    expect(getToken()).toBe('t1')
  })
})
