import { QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { StrictMode } from 'react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { queryClient } from '../api/queryClient'
import { AuthProvider } from '../auth/AuthProvider'
import { readPendingGoogleSignIn, savePendingGoogleSignIn } from '../auth/googleSignIn'
import { returnPath } from '../auth/returnPath'
import { routes } from '../router'

const testUser = { id: '1', name: 'tester' }

function renderAt(entry: string | { pathname: string; state: unknown }) {
  const router = createMemoryRouter(routes, { initialEntries: [entry] })
  render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <AuthProvider>
          <RouterProvider router={router} />
        </AuthProvider>
      </QueryClientProvider>
    </StrictMode>,
  )
  return router
}

/** Answers by path; /users/me defaults to 401 (anonymous) unless overridden. */
function stubApi(responses: Record<string, () => Response>, signedIn = false) {
  const fetchMock = vi.fn<typeof fetch>((path) => {
    if (path === '/api/users/me') {
      return Promise.resolve(signedIn ? Response.json(testUser) : new Response(null, { status: 401 }))
    }
    if (path === '/api/auth/refresh') {
      return Promise.resolve(new Response(null, { status: 401 }))
    }
    if (path === '/api/auth/logout') {
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    const respond = responses[path as string]
    return Promise.resolve(respond ? respond() : new Response(null, { status: 404 }))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function fillAndSubmit() {
  fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'tester@example.com' } })
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
  fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))
}

function callsTo(fetchMock: ReturnType<typeof stubApi>, path: string) {
  return fetchMock.mock.calls.filter(([called]) => called === path)
}

describe('sign in with email', () => {
  it('signs in and returns to the page that asked for it', async () => {
    const fetchMock = stubApi({ '/api/signin': () => Response.json(testUser) })
    const router = renderAt('/bookmarks/new?url=x')

    await screen.findByRole('heading', { name: 'Sign in' })
    fillAndSubmit()

    await waitFor(() => expect(router.state.location.pathname).toBe('/bookmarks/new'))
    expect(router.state.location.search).toBe('?url=x')
    expect(await screen.findByText('tester')).toBeInTheDocument()
    expect(JSON.parse(callsTo(fetchMock, '/api/signin')[0][1]?.body as string)).toEqual({
      email: 'tester@example.com',
      password: 'password123',
    })
  })

  it('shows why signing in failed', async () => {
    stubApi({ '/api/signin': () => Response.json({ message: 'invalid email or password' }, { status: 401 }) })
    renderAt('/signin')

    await screen.findByRole('heading', { name: 'Sign in' })
    fillAndSubmit()

    expect(await screen.findByRole('alert')).toHaveTextContent('invalid email or password')
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeEnabled()
  })

  it('does not show the sign-in form to a signed-in user', async () => {
    stubApi({}, true)
    const router = renderAt('/signin')

    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
  })

  it('stays on the sign-in page when unauthenticated', async () => {
    stubApi({}, false)
    const router = renderAt('/signin')

    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/signin')
  })
})

describe('sign out', () => {
  it.each(['/bookmarks/new', '/users/tester'])('from %s calls logout, goes to sign in and forgets the page', async (path) => {
    const fetchMock = stubApi({}, true)
    const router = renderAt(path)

    fireEvent.click(await screen.findByRole('button', { name: 'Sign out' }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/signin'))
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(router.state.location.state).toBeNull()
    expect(callsTo(fetchMock, '/api/auth/logout')).toHaveLength(1)
  })
})

describe('sign in with Google', () => {
  const googleUrl = 'https://accounts.google.com/o/oauth2/auth?client_id=c&state=s1'

  it('saves the state and the return page before leaving for Google', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { assign })
    stubApi({ '/api/auth/google': () => Response.json({ authUrl: googleUrl }) })
    renderAt({ pathname: '/signin', state: { from: '/bookmarks/new' } })

    fireEvent.click(await screen.findByRole('button', { name: 'Sign in with Google' }))

    await waitFor(() => expect(assign).toHaveBeenCalledWith(googleUrl))
    expect(readPendingGoogleSignIn()).toEqual({ state: 's1', from: '/bookmarks/new' })
  })

  it('enables the buttons again when the page is restored from the cache', async () => {
    vi.stubGlobal('location', { assign: vi.fn() })
    stubApi({ '/api/auth/google': () => Response.json({ authUrl: googleUrl }) })
    renderAt('/signin')
    const button = await screen.findByRole('button', { name: 'Sign in with Google' })
    fireEvent.click(button)
    await waitFor(() => expect(readPendingGoogleSignIn()).not.toBeNull())
    expect(button).toBeDisabled()

    fireEvent(window, Object.assign(new Event('pageshow'), { persisted: true }))

    expect(button).toBeEnabled()
  })

  it('says so when the server has no Google settings', async () => {
    stubApi({ '/api/auth/google': () => new Response(null, { status: 501 }) })
    renderAt('/signin')

    fireEvent.click(await screen.findByRole('button', { name: 'Sign in with Google' }))

    expect(await screen.findByRole('status')).toHaveTextContent('not set up')
    expect(screen.getByRole('button', { name: 'Sign in with Google' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeEnabled()
  })

  it('completes the sign-in once and returns to the saved page', async () => {
    const fetchMock = stubApi({ '/api/auth/google/callback': () => Response.json(testUser) })
    savePendingGoogleSignIn({ state: 's1', from: '/bookmarks/new' })
    const router = renderAt('/auth/google/callback?code=c1&state=s1')

    await waitFor(() => expect(router.state.location.pathname).toBe('/bookmarks/new'))
    expect(readPendingGoogleSignIn()).toBeNull()
    const calls = callsTo(fetchMock, '/api/auth/google/callback')
    expect(calls).toHaveLength(1)
    expect(JSON.parse(calls[0][1]?.body as string)).toEqual({ code: 'c1', state: 's1' })
  })

  it.each([
    ['another state', 's1', '?code=c1&state=forged'],
    ['no saved state', null, '?code=c1&state=s1'],
    ['no state', 's1', '?code=c1'],
    ['no code', 's1', '?state=s1'],
    ['a refusal from Google', 's1', '?error=access_denied&state=s1'],
  ])('refuses %s without calling the callback endpoint', async (_name, saved, query) => {
    const fetchMock = stubApi({ '/api/auth/google/callback': () => Response.json(testUser) })
    if (saved) savePendingGoogleSignIn({ state: saved, from: '/' })
    renderAt(`/auth/google/callback${query}`)

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(callsTo(fetchMock, '/api/auth/google/callback')).toHaveLength(0)
  })

  it('says so when the callback finds no Google settings', async () => {
    stubApi({ '/api/auth/google/callback': () => new Response(null, { status: 501 }) })
    savePendingGoogleSignIn({ state: 's1', from: '/' })
    renderAt('/auth/google/callback?code=c1&state=s1')

    expect(await screen.findByRole('alert')).toHaveTextContent('not set up')
  })

  it('shows the error of the backend', async () => {
    stubApi({
      '/api/auth/google/callback': () => Response.json({ message: 'invalid authorization code' }, { status: 400 }),
    })
    savePendingGoogleSignIn({ state: 's1', from: '/' })
    renderAt('/auth/google/callback?code=c1&state=s1')

    expect(await screen.findByRole('alert')).toHaveTextContent('invalid authorization code')
    expect(screen.getByRole('link', { name: 'Back to sign in' })).toBeInTheDocument()
  })
})

describe('an answer that arrives after the user left the page', () => {
  function deferred() {
    let resolve!: (response: Response) => void
    const promise = new Promise<Response>((r) => (resolve = r))
    return { promise, resolve }
  }

  function stubPending(path: string) {
    const response = deferred()
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>((called) => {
        if (called === path) return response.promise
        if (called === '/api/users/me') return Promise.resolve(new Response(null, { status: 401 }))
        if (called === '/api/auth/refresh') return Promise.resolve(new Response(null, { status: 401 }))
        return Promise.resolve(Response.json({ items: [], total: 0 }))
      }),
    )
    return response
  }

  it('still signs in after the Google callback, without moving', async () => {
    const response = stubPending('/api/auth/google/callback')
    savePendingGoogleSignIn({ state: 's1', from: '/bookmarks/new' })
    const router = renderAt('/auth/google/callback?code=c1&state=s1')

    await act(() => router.navigate('/users/tester'))
    await act(async () => response.resolve(Response.json(testUser)))

    expect(await screen.findByText('tester')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/users/tester')
  })

  it('does not leave for Google', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { assign })
    const response = stubPending('/api/auth/google')
    const router = renderAt('/signin')

    fireEvent.click(await screen.findByRole('button', { name: 'Sign in with Google' }))
    await act(() => router.navigate('/signup'))
    await act(async () => response.resolve(Response.json({ authUrl: 'https://accounts.google.com/?state=s1' })))

    expect(assign).not.toHaveBeenCalled()
    expect(readPendingGoogleSignIn()).toBeNull()
  })
})

describe('returnPath', () => {
  it.each([
    [undefined, '/'],
    ['/bookmarks/1?x=y#z', '/bookmarks/1?x=y#z'],
    ['//evil.example', '/'],
    ['https://evil.example', '/'],
    ['/\\evil.example', '/'],
    ['/\t/evil.example', '/'],
  ])('turns %s into %s', (from, expected) => {
    expect(returnPath(from)).toBe(expected)
  })
})

describe('Google callback in link mode', () => {
  it('links Google account and navigates to /settings', async () => {
    savePendingGoogleSignIn({ state: 's1', from: '/settings', mode: 'link' })
    const fetchMock = stubApi({
      '/api/users/me': () => Response.json(testUser),
      '/api/users/me/google/link': () =>
        Response.json({
          id: testUser.id,
          name: testUser.name,
          email: 't@example.com',
          hasPassword: true,
          hasGoogle: true,
          createdAt: '',
          updatedAt: '',
        }),
    })
    const router = renderAt('/auth/google/callback?code=c1&state=s1')

    await waitFor(() => expect(router.state.location.pathname).toBe('/settings'))
    expect(callsTo(fetchMock, '/api/users/me/google/link')).toHaveLength(1)
  })

  it('shows link-specific heading and back link on error', async () => {
    savePendingGoogleSignIn({ state: 's1', from: '/settings', mode: 'link' })
    stubApi({
      '/api/users/me': () => Response.json(testUser),
      '/api/users/me/google/link': () => Response.json({ message: 'conflict' }, { status: 409 }),
    })
    renderAt('/auth/google/callback?code=c1&state=s1')

    expect(await screen.findByRole('heading', { name: 'Linking Google account' })).toBeInTheDocument()
    expect(await screen.findByRole('alert')).toHaveTextContent('conflict')
    expect(screen.getByRole('link', { name: 'Back to account settings' })).toHaveAttribute('href', '/settings')
  })
})
