import { fireEvent, render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../auth/AuthProvider'
import { routes } from '../router'

function renderAt(path: string, fetchImpl: typeof fetch) {
  vi.stubGlobal('fetch', vi.fn(fetchImpl))
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  render(
    <AuthProvider>
      <RouterProvider router={router} />
    </AuthProvider>,
  )
  return router
}

describe('Password reset pages', () => {
  it('submits password reset request and states email delivery is not configured', async () => {
    renderAt('/password-reset', async (url, init) => {
      if (url === '/api/users/me') return new Response(null, { status: 401 })
      if (url === '/api/auth/password-reset' && init?.method === 'POST') {
        return new Response(null, { status: 204 })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByRole('heading', { name: 'Reset password' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'alice@example.com' } })
    fireEvent.click(screen.getByRole('button', { name: 'Request password reset' }))

    expect(
      await screen.findByText('Request accepted. Email delivery is not configured yet, so no email was sent.'),
    ).toBeInTheDocument()
  })

  it('does not auto-submit confirm token on mount and completes on button click', async () => {
    let confirmCalls = 0
    renderAt('/password-reset/confirm?token=abc-token', async (url, init) => {
      if (url === '/api/users/me') return new Response(null, { status: 401 })
      if (url === '/api/auth/password-reset/confirm' && init?.method === 'POST') {
        confirmCalls += 1
        return new Response(null, { status: 204 })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByRole('heading', { name: 'Set a new password' })).toBeInTheDocument()
    expect(confirmCalls).toBe(0)
    expect(screen.getByLabelText('Reset token')).toHaveValue('abc-token')

    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'new-strong-password-123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Reset password' }))

    expect(
      await screen.findByText('Your password has been updated and all sessions have been signed out.'),
    ).toBeInTheDocument()
    expect(confirmCalls).toBe(1)
  })

  it('validates password length and byte limit before submitting', async () => {
    let confirmCalls = 0
    renderAt('/password-reset/confirm?token=abc-token', async (url, init) => {
      if (url === '/api/users/me') return new Response(null, { status: 401 })
      if (url === '/api/auth/password-reset/confirm' && init?.method === 'POST') {
        confirmCalls += 1
        return new Response(null, { status: 204 })
      }
      return new Response(null, { status: 404 })
    })

    expect(await screen.findByRole('heading', { name: 'Set a new password' })).toBeInTheDocument()
    const passwordInput = screen.getByLabelText('New password')

    // 11 code points (22 UTF-16 code units) must fail the 12-code-point minimum.
    fireEvent.change(passwordInput, { target: { value: '🔑'.repeat(11) } })
    fireEvent.click(screen.getByRole('button', { name: 'Reset password' }))
    expect(screen.getByText('Use at least 12 characters.')).toBeInTheDocument()
    expect(confirmCalls).toBe(0)

    // 19 4-byte emoji (76 UTF-8 bytes) must fail the 72-byte limit immediately.
    fireEvent.change(passwordInput, { target: { value: '🔑'.repeat(19) } })
    expect(screen.getByText(/Use at most 72 bytes/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Reset password' }))
    expect(confirmCalls).toBe(0)
  })
})
