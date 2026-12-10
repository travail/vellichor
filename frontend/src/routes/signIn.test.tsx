import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { StrictMode } from 'react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../auth/AuthProvider'
import { readPendingGoogleSignIn, savePendingGoogleSignIn } from '../auth/googleSignIn'
import { returnPath } from '../auth/returnPath'
import { getToken, setToken } from '../auth/tokenStore'
import { routes } from '../router'

afterEach(() => sessionStorage.clear())

function renderAt(entry: string | { pathname: string; state: unknown }) {
  const router = createMemoryRouter(routes, { initialEntries: [entry] })
  render(
    <StrictMode>
      <AuthProvider>
        <RouterProvider router={router} />
      </AuthProvider>
    </StrictMode>,
  )
  return router
}

/** Answers by path; /users/me always succeeds. */
function stubApi(responses: Record<string, () => Response>) {
  const fetchMock = vi.fn<typeof fetch>((path) => {
    if (path === '/api/users/me') return Promise.resolve(Response.json({ id: '1', name: 'tester' }))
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
  it('stores the token and returns to the page that asked for it', async () => {
    const fetchMock = stubApi({ '/api/signin': () => Response.json({ token: 't1' }) })
    const router = renderAt('/bookmarks/new?url=x')

    await screen.findByRole('heading', { name: 'Sign in' })
    fillAndSubmit()

    await waitFor(() => expect(router.state.location.pathname).toBe('/bookmarks/new'))
    expect(router.state.location.search).toBe('?url=x')
    expect(getToken()).toBe('t1')
    expect(await screen.findByText('tester')).toBeInTheDocument()
    expect(JSON.parse(callsTo(fetchMock, '/api/signin')[0][1]?.body as string)).toEqual({
      email: 'tester@example.com',
      password: 'password123',
    })
  })

  it('shows why signing in failed', async () => {
    stubApi({ '/api/signin': () => Response.json({ message: 'invalid email or password' }, { status: 401 }) })
    renderAt('/signin')

    fillAndSubmit()

    expect(await screen.findByRole('alert')).toHaveTextContent('invalid email or password')
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeEnabled()
    expect(getToken()).toBeNull()
  })

  it('does not show the sign-in form to a signed-in user', async () => {
    stubApi({})
    setToken('t1')
    const router = renderAt('/signin')

    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
  })
})

describe('sign out', () => {
  it.each(['/bookmarks/new', '/users/tester'])('from %s goes to sign in and forgets the page', async (path) => {
    stubApi({})
    setToken('t1')
    const router = renderAt(path)

    fireEvent.click(await screen.findByRole('button', { name: 'Sign out' }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/signin'))
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(router.state.location.state).toBeNull()
    expect(getToken()).toBeNull()
  })
})

describe('sign in with Google', () => {
  const googleUrl = 'https://accounts.google.com/o/oauth2/auth?client_id=c&state=s1'

  it('saves the state and the return page before leaving for Google', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { assign })
    stubApi({ '/api/auth/google': () => Response.json({ authUrl: googleUrl }) })
    renderAt({ pathname: '/signin', state: { from: '/bookmarks/new' } })

    fireEvent.click(screen.getByRole('button', { name: 'Sign in with Google' }))

    await waitFor(() => expect(assign).toHaveBeenCalledWith(googleUrl))
    expect(readPendingGoogleSignIn()).toEqual({ state: 's1', from: '/bookmarks/new' })
  })

  it('says so when the server has no Google settings', async () => {
    stubApi({ '/api/auth/google': () => new Response(null, { status: 501 }) })
    renderAt('/signin')

    fireEvent.click(screen.getByRole('button', { name: 'Sign in with Google' }))

    expect(await screen.findByRole('status')).toHaveTextContent('not set up')
    expect(screen.getByRole('button', { name: 'Sign in with Google' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeEnabled()
  })

  it('completes the sign-in once and returns to the saved page', async () => {
    const fetchMock = stubApi({ '/api/auth/google/callback': () => Response.json({ token: 'g1' }) })
    savePendingGoogleSignIn({ state: 's1', from: '/bookmarks/new' })
    const router = renderAt('/auth/google/callback?code=c1&state=s1')

    await waitFor(() => expect(router.state.location.pathname).toBe('/bookmarks/new'))
    expect(getToken()).toBe('g1')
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
  ])('refuses %s without calling the backend', async (_name, saved, query) => {
    const fetchMock = stubApi({ '/api/auth/google/callback': () => Response.json({ token: 'g1' }) })
    if (saved) savePendingGoogleSignIn({ state: saved, from: '/' })
    renderAt(`/auth/google/callback${query}`)

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
    expect(getToken()).toBeNull()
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

describe('returnPath', () => {
  it.each([
    [undefined, '/'],
    ['/bookmarks/1?x=y#z', '/bookmarks/1?x=y#z'],
    ['//evil.example', '/'],
    ['https://evil.example', '/'],
  ])('turns %s into %s', (from, expected) => {
    expect(returnPath(from)).toBe(expected)
  })
})
