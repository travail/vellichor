import { render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { AuthProvider } from './auth/AuthProvider'
import { getToken, setToken } from './auth/tokenStore'
import { routes } from './router'

function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  render(
    <AuthProvider>
      <RouterProvider router={router} />
    </AuthProvider>,
  )
  return router
}

function heading(name: string) {
  return screen.findByRole('heading', { name })
}

describe('routes', () => {
  it('sends an anonymous visitor to sign in, remembering the page', async () => {
    const router = renderAt('/bookmarks/new?url=x#y')

    expect(await heading('Sign in')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/signin')
    expect(router.state.location.state).toEqual({ from: '/bookmarks/new?url=x#y' })
  })

  it('shows a protected page to a signed-in user', async () => {
    setToken('t1')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({ id: '1', name: 'tester' })))

    renderAt('/')

    expect(await heading('Bookmarks')).toBeInTheDocument()
    expect(screen.getByText('tester')).toBeInTheDocument()
  })

  it('signs out when the stored token is refused', async () => {
    setToken('expired')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 401 })))

    renderAt('/')

    expect(await heading('Sign in')).toBeInTheDocument()
    expect(getToken()).toBeNull()
  })

  it('shows an error instead of signing out when the server fails', async () => {
    setToken('t1')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 500 })))

    renderAt('/')

    expect(await screen.findByRole('alert')).toHaveTextContent('500')
    expect(getToken()).toBe('t1')
  })

  it.each(['/tester', '/@', '/users/tester'])('finds no page at %s', (path) => {
    renderAt(path)

    expect(screen.getByText('Page not found.')).toBeInTheDocument()
  })

  it.each([
    ['/signup', 'Sign up'],
    ['/signup/verify/abc', 'Verify email'],
    ['/auth/google/callback?code=c', 'Signing in with Google'],
    ['/@tester', 'Public bookmarks of @tester'],
  ])('serves %s without signing in', async (path, title) => {
    renderAt(path)

    expect(await heading(title)).toBeInTheDocument()
  })
})
