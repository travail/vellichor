import { afterEach, describe, expect, it, vi } from 'vitest'
import { advanceSessionEpoch, ApiError, apiFetch, apiRequest, setOnUnauthenticated } from './client'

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
  afterEach(() => {
    setOnUnauthenticated(null)
    vi.restoreAllMocks()
  })

  it('prefixes /api, uses same-origin credentials, and sends json', async () => {
    const fetchMock = stubFetch(Response.json({ ok: true }))

    await expect(apiFetch('/bookmarks', { method: 'POST', json: { url: 'u' } })).resolves.toEqual({ ok: true })

    expect(fetchMock.mock.calls[0][0]).toBe('/api/bookmarks')
    expect(fetchMock.mock.calls[0][1]).toMatchObject({
      method: 'POST',
      body: '{"url":"u"}',
      credentials: 'same-origin',
    })
    expect(sentHeaders(fetchMock).has('Authorization')).toBe(false)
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

  it('reads message, code, requestId, and existingBookmarkId from the error body', async () => {
    stubFetch(
      Response.json(
        {
          message: 'url already bookmarked',
          code: 'conflict',
          requestId: 'req-123',
          existingBookmarkId: 'bm-123',
        },
        { status: 409 },
      ),
    )

    const error = await failure(apiFetch('/bookmarks'))

    expect(error).toMatchObject({
      status: 409,
      message: 'url already bookmarked',
      code: 'conflict',
      requestId: 'req-123',
      existingBookmarkId: 'bm-123',
    })
  })

  it('ignores empty existingBookmarkId in the error body', async () => {
    stubFetch(Response.json({ message: 'url already bookmarked', existingBookmarkId: '' }, { status: 409 }))

    const error = await failure(apiFetch('/bookmarks'))

    expect(error).toMatchObject({ status: 409, message: 'url already bookmarked' })
    expect(error).toHaveProperty('existingBookmarkId', undefined)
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

describe('401 handling and single-flight refresh', () => {
  afterEach(() => {
    setOnUnauthenticated(null)
    vi.restoreAllMocks()
  })

  it('refreshes once across concurrent 401s and retries each request', async () => {
    let refreshed = false
    let refreshCalls = 0
    const fetchMock = vi.fn<typeof fetch>(async (url) => {
      if (url === '/api/auth/refresh') {
        refreshCalls += 1
        await Promise.resolve()
        refreshed = true
        return Response.json({ id: '1', name: 'tester' })
      }
      if (!refreshed) return new Response(null, { status: 401 })
      return Response.json({ path: url })
    })
    vi.stubGlobal('fetch', fetchMock)

    const [a, b] = await Promise.all([apiFetch('/bookmarks'), apiFetch('/tags')])

    expect(refreshCalls).toBe(1)
    expect(a).toEqual({ path: '/api/bookmarks' })
    expect(b).toEqual({ path: '/api/tags' })
  })

  it('does not pass caller AbortSignal to the shared refresh request', async () => {
    let refreshSignal: AbortSignal | null | undefined
    let meCalls = 0
    const fetchMock = vi.fn<typeof fetch>(async (url, init) => {
      if (url === '/api/auth/refresh') {
        refreshSignal = init?.signal
        return Response.json({ id: '1', name: 'tester' })
      }
      meCalls += 1
      return meCalls === 1
        ? new Response(null, { status: 401 })
        : Response.json({ id: '1', name: 'tester' })
    })
    vi.stubGlobal('fetch', fetchMock)

    const controller = new AbortController()
    await apiFetch('/users/me', { signal: controller.signal })

    expect(refreshSignal).toBeUndefined()
  })

  it('calls onUnauthenticated when refresh returns 401', async () => {
    const onUnauth = vi.fn()
    setOnUnauthenticated(onUnauth)
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(async () => new Response(null, { status: 401 })),
    )

    await failure(apiFetch('/users/me'))

    expect(onUnauth).toHaveBeenCalledTimes(1)
  })

  it('does not call onUnauthenticated when refresh fails with 500', async () => {
    const onUnauth = vi.fn()
    setOnUnauthenticated(onUnauth)
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(async (url) =>
        new Response(null, { status: url === '/api/auth/refresh' ? 500 : 401 }),
      ),
    )

    const err = await failure(apiFetch('/users/me'))

    expect(err.status).toBe(500)
    expect(onUnauth).not.toHaveBeenCalled()
  })

  it('ignores stale refresh 401 after session epoch advances', async () => {
    const onUnauth = vi.fn()
    setOnUnauthenticated(onUnauth)
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(async (url) => {
        if (url === '/api/auth/refresh') {
          advanceSessionEpoch()
          return new Response(null, { status: 401 })
        }
        return new Response(null, { status: 401 })
      }),
    )

    await failure(apiFetch('/users/me'))

    expect(onUnauth).not.toHaveBeenCalled()
  })

  it('converts a network error during refresh into ApiError(0)', async () => {
    const onUnauth = vi.fn()
    setOnUnauthenticated(onUnauth)
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(async (url) => {
        if (url === '/api/auth/refresh') throw new TypeError('offline')
        return new Response(null, { status: 401 })
      }),
    )

    const err = await failure(apiFetch('/users/me'))

    expect(err.status).toBe(0)
    expect(err.message).toBe('Cannot reach the server')
    expect(onUnauth).not.toHaveBeenCalled()
  })

  it('does not attempt refresh on /signin', async () => {
    const onUnauth = vi.fn()
    setOnUnauthenticated(onUnauth)
    const fetchMock = stubFetch(Response.json({ message: 'invalid email or password' }, { status: 401 }))

    await failure(apiFetch('/signin', { method: 'POST', json: {} }))

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(onUnauth).not.toHaveBeenCalled()
  })
})
