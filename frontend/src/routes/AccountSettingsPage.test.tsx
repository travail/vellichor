import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { queryClient } from '../api/queryClient'
import { AuthProvider } from '../auth/AuthProvider'
import { routes } from '../router'

function renderSettings(fetchImpl: typeof fetch) {
  vi.stubGlobal('fetch', vi.fn(fetchImpl))
  const router = createMemoryRouter(routes, { initialEntries: ['/settings'] })
  render(
    <QueryClientProvider client={queryClient}>
      <AuthProvider>
        <RouterProvider router={router} />
      </AuthProvider>
    </QueryClientProvider>,
  )
  return router
}

const passwordAccount = {
  id: 'u1',
  name: 'alice',
  email: 'alice@example.com',
  hasPassword: true,
  hasGoogle: false,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
}

describe('AccountSettingsPage', () => {
  it('displays account details and updates username', async () => {
    renderSettings(async (url, init) => {
      if (url === '/api/users/me') return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      if (url === '/api/users/me/account') return Response.json(passwordAccount)
      if (url === '/api/users/me' && init?.method === 'PATCH') {
        return Response.json({ id: 'u1', name: 'alice-new', createdAt: '', updatedAt: '' })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByText('alice@example.com')).toBeInTheDocument()
    const input = screen.getByLabelText('New username')
    fireEvent.change(input, { target: { value: 'alice-new' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save username' }))

    expect(await screen.findByText('Username updated.')).toBeInTheDocument()
  })

  it('shows 403 error on wrong password during delete without triggering refresh or sign-out', async () => {
    let refreshCalls = 0
    renderSettings(async (url, init) => {
      if (url === '/api/users/me' && !init?.method) {
        return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      }
      if (url === '/api/users/me/account') return Response.json(passwordAccount)
      if (url === '/api/tokens') return Response.json({ items: [] })
      if (url === '/api/users/me/sessions') return Response.json({ sessions: [] })
      if (url === '/api/auth/refresh') {
        refreshCalls += 1
        return new Response(null, { status: 401 })
      }
      if (url === '/api/users/me' && init?.method === 'DELETE') {
        return Response.json({ message: 'invalid password' }, { status: 403 })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByText('alice@example.com')).toBeInTheDocument()
    const pwInputs = screen.getAllByLabelText('Current password')
    fireEvent.change(pwInputs.at(-1)!, { target: { value: 'wrong-pass' } })
    fireEvent.click(screen.getByRole('button', { name: 'Delete account' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('invalid password')
    expect(refreshCalls).toBe(0)
    expect(screen.getByRole('heading', { name: 'Account settings' })).toBeInTheDocument()
  })

  it('deletes account and navigates to /signin without calling logout', async () => {
    let logoutCalls = 0
    const router = renderSettings(async (url, init) => {
      if (url === '/api/users/me' && !init?.method) {
        return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      }
      if (url === '/api/users/me/account') return Response.json(passwordAccount)
      if (url === '/api/auth/logout') {
        logoutCalls += 1
        return new Response(null, { status: 204 })
      }
      if (url === '/api/users/me' && init?.method === 'DELETE') {
        return new Response(null, { status: 204 })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByText('alice@example.com')).toBeInTheDocument()
    const pwInputs = screen.getAllByLabelText('Current password')
    fireEvent.change(pwInputs.at(-1)!, { target: { value: 'correct-password-123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Delete account' }))

    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/signin')
    })
    expect(router.state.location.state).toBeNull()
    expect(logoutCalls).toBe(0)
  })

  it('shows a retry button when loading account fails and recovers on retry', async () => {
    let attempts = 0
    renderSettings(async (url) => {
      if (url === '/api/users/me') return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      if (url === '/api/users/me/account') {
        attempts += 1
        if (attempts === 1) return Response.json({ message: 'temporary failure' }, { status: 500 })
        return Response.json(passwordAccount)
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByRole('alert')).toHaveTextContent('temporary failure')
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByText('alice@example.com')).toBeInTheDocument()
    expect(attempts).toBe(2)
  })

  it('validates username before sending PATCH request', async () => {
    let patchCalls = 0
    renderSettings(async (url, init) => {
      if (url === '/api/users/me' && !init?.method) {
        return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      }
      if (url === '/api/users/me/account') return Response.json(passwordAccount)
      if (url === '/api/users/me' && init?.method === 'PATCH') {
        patchCalls += 1
        return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByText('alice@example.com')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('New username'), { target: { value: 'ab' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save username' }))

    expect(screen.getByText('Use 3 to 30 characters.')).toBeInTheDocument()
    expect(patchCalls).toBe(0)
  })

  it('clears previous username status message when validation fails on resubmit', async () => {
    renderSettings(async (url, init) => {
      if (url === '/api/users/me' && !init?.method) {
        return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      }
      if (url === '/api/users/me/account') return Response.json(passwordAccount)
      if (url === '/api/users/me' && init?.method === 'PATCH') {
        return Response.json({ id: 'u1', name: 'alice-new', createdAt: '', updatedAt: '' })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByText('alice@example.com')).toBeInTheDocument()
    const input = screen.getByLabelText('New username')
    fireEvent.change(input, { target: { value: 'alice-new' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save username' }))
    expect(await screen.findByText('Username updated.')).toBeInTheDocument()

    fireEvent.change(input, { target: { value: 'ab' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save username' }))
    expect(screen.queryByText('Username updated.')).not.toBeInTheDocument()
    expect(screen.getByText('Use 3 to 30 characters.')).toBeInTheDocument()
  })

  it('sets password for a Google-only account and disables Google disconnect until password is set', async () => {
    let hasPassword = false
    let setPwBody: Record<string, unknown> | undefined
    renderSettings(async (url, init) => {
      if (url === '/api/users/me' && !init?.method) {
        return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      }
      if (url === '/api/users/me/account') {
        return Response.json({ ...passwordAccount, hasPassword, hasGoogle: true })
      }
      if (url === '/api/users/me/sessions') return Response.json({ sessions: [] })
      if (url === '/api/users/me/password' && init?.method === 'PUT') {
        setPwBody = JSON.parse(String(init.body)) as Record<string, unknown>
        hasPassword = true
        return new Response(null, { status: 204 })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByText('Set a password before disconnecting your Google account so you do not lose access.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Disconnect Google' })).toBeDisabled()

    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'new-strong-password-123' } })
    fireEvent.change(screen.getByLabelText('Confirm new password'), { target: { value: 'new-strong-password-123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Set password' }))

    expect(await screen.findByText('Password set.')).toBeInTheDocument()
    expect(setPwBody).toEqual({ newPassword: 'new-strong-password-123' })
  })

  it('manages active sessions (list, revoke other, sign out current)', async () => {
    let sessions = [
      {
        id: 's1',
        userAgent: 'Firefox/130',
        ipAddress: '192.0.2.1',
        createdAt: '2026-01-01T00:00:00Z',
        lastActiveAt: '2026-01-02T00:00:00Z',
        expiresAt: '2026-02-01T00:00:00Z',
        isCurrent: true,
      },
      {
        id: 's2',
        userAgent: 'Chrome/130',
        ipAddress: '198.51.100.2',
        createdAt: '2026-01-01T00:00:00Z',
        lastActiveAt: '2026-01-01T12:00:00Z',
        expiresAt: '2026-02-01T00:00:00Z',
        isCurrent: false,
      },
    ]
    const router = renderSettings(async (url, init) => {
      if (url === '/api/users/me' && !init?.method) {
        return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
      }
      if (url === '/api/users/me/account') return Response.json(passwordAccount)
      if (url === '/api/users/me/sessions' && !init?.method) return Response.json({ sessions })
      if (url === '/api/users/me/sessions/s2' && init?.method === 'DELETE') {
        sessions = sessions.filter((s) => s.id !== 's2')
        return new Response(null, { status: 204 })
      }
      if (url === '/api/users/me/sessions/s1' && init?.method === 'DELETE') {
        return new Response(null, { status: 204 })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByText('Firefox/130')).toBeInTheDocument()
    expect(screen.getByText('Chrome/130')).toBeInTheDocument()
    expect(screen.getByText('Current session')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }))
    expect(await screen.findByText('Session signed out.')).toBeInTheDocument()
    expect(screen.queryByText('Chrome/130')).not.toBeInTheDocument()

    const signOutButtons = screen.getAllByRole('button', { name: 'Sign out' })
    fireEvent.click(signOutButtons.at(-1)!)
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/signin')
    })
  })
})
