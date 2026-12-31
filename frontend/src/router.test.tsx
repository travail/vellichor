import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider, type NonIndexRouteObject, type RouteObject } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { queryClient } from './api/queryClient'
import { AuthProvider } from './auth/AuthProvider'
import { routes } from './router'

function stubSession(response: () => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn<typeof fetch>(async (url) => {
      if (url === '/api/users/me') return response()
      if (url === '/api/auth/refresh') return new Response(null, { status: 401 })
      return Response.json({ items: [], total: 0 })
    }),
  )
}

function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  render(
    <QueryClientProvider client={queryClient}>
      <AuthProvider>
        <RouterProvider router={router} />
      </AuthProvider>
    </QueryClientProvider>,
  )
  return router
}

function heading(name: string) {
  return screen.findByRole('heading', { name })
}

describe('routes', () => {
  it('sends an anonymous visitor to sign in, remembering the page', async () => {
    stubSession(() => new Response(null, { status: 401 }))
    const router = renderAt('/bookmarks/new?url=x#y')

    expect(await heading('Sign in')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/signin')
    expect(router.state.location.state).toEqual({ from: '/bookmarks/new?url=x#y' })
  })

  it('shows a protected page to a signed-in user', async () => {
    stubSession(() => Response.json({ id: '1', name: 'tester' }))

    renderAt('/')

    expect(await heading('Bookmarks')).toBeInTheDocument()
    expect(screen.getByText('tester')).toBeInTheDocument()
  })

  it('signs out when the session is refused', async () => {
    stubSession(() => new Response(null, { status: 401 }))

    renderAt('/')

    expect(await heading('Sign in')).toBeInTheDocument()
  })

  it('shows an error instead of signing out when the server fails', async () => {
    stubSession(() => new Response(null, { status: 500 }))

    renderAt('/')

    expect(await screen.findByRole('alert')).toHaveTextContent('500')
  })

  it('recovers to signed-in when retrying after a server error', async () => {
    let meCalls = 0
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation((url: string) => {
        if (url === '/api/users/me') {
          meCalls += 1
          return Promise.resolve(
            meCalls === 1
              ? new Response(null, { status: 500 })
              : Response.json({ id: '1', name: 'tester' }),
          )
        }
        return Promise.resolve(Response.json({ items: [], total: 0 }))
      }),
    )

    renderAt('/')

    expect(await screen.findByRole('alert')).toHaveTextContent('500')

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await heading('Bookmarks')).toBeInTheDocument()
    expect(screen.getByText('tester')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it.each(['/tester', '/@', '/users/tester'])('finds no page at %s', async (path) => {
    stubSession(() => new Response(null, { status: 401 }))
    renderAt(path)

    expect(await screen.findByText('Page not found.')).toBeInTheDocument()
  })

  it('updates document.title on /signin', async () => {
    stubSession(() => new Response(null, { status: 401 }))
    renderAt('/signin')

    expect(await heading('Sign in')).toBeInTheDocument()
    expect(document.title).toBe('Sign in — vellichor')
  })

  it('updates document.title on NotFoundPage', async () => {
    stubSession(() => new Response(null, { status: 401 }))
    renderAt('/non-existent-path')

    expect(await screen.findByText('Page not found.')).toBeInTheDocument()
    expect(document.title).toBe('Page not found — vellichor')
  })

  it('provides a skip link and marks the current nav link with aria-current', async () => {
    stubSession(() => new Response(null, { status: 401 }))
    renderAt('/signin')

    expect(await heading('Sign in')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Skip to main content' })).toHaveAttribute('href', '#main-content')
    expect(document.getElementById('main-content')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Sign in' })).toHaveAttribute('aria-current', 'page')
  })

  it.each([
    ['/signup', 'Sign up'],
    ['/signup/verify/abc', 'Verify email'],
    ['/password-reset', 'Reset password'],
    ['/password-reset/confirm?token=abc', 'Set a new password'],
    ['/auth/google/callback?code=c', 'Signing in with Google'],
    ['/@tester', 'Public bookmarks of @tester'],
  ])('serves %s without signing in', async (path, title) => {
    stubSession(() => new Response(null, { status: 401 }))
    renderAt(path)

    expect(await heading(title)).toBeInTheDocument()
  })

  it('renders ErrorPage inside RootLayout with a link back to bookmarks when a child route throws', async () => {
    stubSession(() => new Response(null, { status: 401 }))
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    try {
      function Boom(): never {
        throw new Error('boom')
      }
      const root = routes[0] as NonIndexRouteObject
      const errorBoundary = root.children![0] as NonIndexRouteObject
      const customRoutes: RouteObject[] = [
        {
          ...root,
          children: [
            {
              ...errorBoundary,
              children: [...(errorBoundary.children ?? []), { path: 'boom', element: <Boom /> }],
            },
          ],
        },
      ]
      const router = createMemoryRouter(customRoutes, { initialEntries: ['/boom'] })
      render(
        <QueryClientProvider client={queryClient}>
          <AuthProvider>
            <RouterProvider router={router} />
          </AuthProvider>
        </QueryClientProvider>,
      )

      expect(await screen.findByText('Something went wrong.')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
      expect(screen.getByRole('link', { name: 'vellichor' })).toHaveAttribute('href', '/')
      expect(screen.getByRole('link', { name: 'Back to bookmarks' })).toHaveAttribute('href', '/')
    } finally {
      errorSpy.mockRestore()
    }
  })
})
