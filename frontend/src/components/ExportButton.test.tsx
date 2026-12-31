import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AuthContext, type AuthState } from '../auth/auth-context'
import { AuthProvider } from '../auth/AuthProvider'
import { ExportButton } from './ExportButton'
import { ToastProvider } from './ToastProvider'

const me = () => Response.json({ id: '1', name: 'tester' })

// Answers /users/me for AuthProvider and hands the export to the test.
function stubExport(answer: () => Response | Promise<Response>) {
  const fetch = vi.fn<typeof globalThis.fetch>(async (path) => {
    if (path === '/api/users/me') return me()
    if (path === '/api/auth/refresh') return new Response(null, { status: 401 })
    return answer()
  })
  vi.stubGlobal('fetch', fetch)
  return fetch
}

async function renderSignedIn() {
  render(
    <AuthProvider>
      <ToastProvider>
        <ExportButton />
      </ToastProvider>
    </AuthProvider>,
  )
  return screen.findByRole('button', { name: 'Export as HTML' })
}

describe('ExportButton', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('downloads the file using same-origin credentials, naming it with the date', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 0, 5, 23, 30))
    const create = vi.fn().mockReturnValue('blob:export')
    URL.createObjectURL = create
    URL.revokeObjectURL = vi.fn()
    const saved: string[] = []
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      saved.push(`${this.download} ${this.href}`)
    })
    const fetch = stubExport(() => new Response('<!DOCTYPE NETSCAPE-Bookmark-file-1>'))

    fireEvent.click(await renderSignedIn())

    await waitFor(() => expect(saved).toEqual(['vellichor-bookmarks-2026-01-05.html blob:export']))
    const call = fetch.mock.calls.find(([path]) => path === '/api/bookmarks/export') as unknown as [string, RequestInit]
    expect(call[1].credentials).toBe('same-origin')
    expect(new Headers(call[1].headers).has('Authorization')).toBe(false)
    expect(await (create.mock.calls[0][0] as Blob).text()).toContain('NETSCAPE')
  })

  it('shows a network error toast with retry and dismisses it when retrying', async () => {
    let calls = 0
    stubExport(() => {
      calls += 1
      if (calls === 1) return Promise.reject(new TypeError('offline'))
      return new Response('<!DOCTYPE NETSCAPE-Bookmark-file-1>')
    })
    URL.createObjectURL = vi.fn().mockReturnValue('blob:export')
    URL.revokeObjectURL = vi.fn()
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    fireEvent.click(await renderSignedIn())

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('Cannot reach the server')
    expect(alert).toHaveAttribute('aria-live', 'assertive')
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
    expect(calls).toBe(2)
  })

  it('can be dismissed', async () => {
    stubExport(() => Promise.reject(new TypeError('offline')))

    fireEvent.click(await renderSignedIn())
    fireEvent.click(await screen.findByRole('button', { name: 'Dismiss' }))

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('explains the sign-out after a refused session and clears it on re-sign-in', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof globalThis.fetch>(async () => new Response(null, { status: 401 })),
    )
    const userA: AuthState = {
      status: 'signed-in',
      user: { id: 'u1', name: 'alice', createdAt: '', updatedAt: '' },
    }
    const userB: AuthState = {
      status: 'signed-in',
      user: { id: 'u2', name: 'bob', createdAt: '', updatedAt: '' },
    }
    const baseCtx = { signIn: vi.fn(), updateUser: vi.fn(), clearSession: vi.fn(), signOut: vi.fn(), retry: vi.fn() }

    const { rerender } = render(
      <AuthContext.Provider value={{ ...baseCtx, auth: userA }}>
        <ToastProvider>
          <ExportButton />
        </ToastProvider>
      </AuthContext.Provider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Export as HTML' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Your session has expired')

    rerender(
      <AuthContext.Provider value={{ ...baseCtx, auth: { status: 'anonymous' } }}>
        <ToastProvider>
          <ExportButton />
        </ToastProvider>
      </AuthContext.Provider>,
    )
    expect(screen.getByRole('alert')).toHaveTextContent('Your session has expired')

    rerender(
      <AuthContext.Provider value={{ ...baseCtx, auth: userB }}>
        <ToastProvider>
          <ExportButton />
        </ToastProvider>
      </AuthContext.Provider>,
    )
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
