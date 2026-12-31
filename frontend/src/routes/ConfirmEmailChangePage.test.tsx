import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../auth/AuthProvider'
import { routes } from '../router'

describe('ConfirmEmailChangePage', () => {
  it('does not auto-submit token on mount and navigates to /signin without from state on completion', async () => {
    let confirmCalls = 0
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(async (url, init) => {
        if (url === '/api/users/me') {
          return Response.json({ id: 'u1', name: 'alice', createdAt: '', updatedAt: '' })
        }
        if (url === '/api/users/me/email-change/confirm' && init?.method === 'POST') {
          confirmCalls += 1
          return new Response(null, { status: 204 })
        }
        return new Response(null, { status: 404 })
      }),
    )

    const router = createMemoryRouter(routes, {
      initialEntries: ['/settings/email/confirm?token=email-token'],
    })
    render(
      <AuthProvider>
        <RouterProvider router={router} />
      </AuthProvider>,
    )

    expect(await screen.findByRole('heading', { name: 'Confirm email change' })).toBeInTheDocument()
    expect(confirmCalls).toBe(0)
    expect(screen.getByLabelText('Verification token')).toHaveValue('email-token')

    fireEvent.click(screen.getByRole('button', { name: 'Confirm email change' }))

    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/signin')
    })
    expect(router.state.location.state).toBeNull()
    expect(confirmCalls).toBe(1)
  })
})
