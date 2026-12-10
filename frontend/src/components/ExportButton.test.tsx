import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../auth/AuthProvider'
import { clearToken, getToken, setToken } from '../auth/tokenStore'
import { ExportButton } from './ExportButton'

const me = () => Response.json({ id: '1', name: 'tester' })

// Answers /users/me for AuthProvider and hands the export to the test.
function stubExport(answer: () => Response | Promise<Response>) {
  const fetch = vi.fn(async (path: string) => (path === '/api/users/me' ? me() : answer()))
  vi.stubGlobal('fetch', fetch)
  return fetch
}

function renderSignedIn() {
  setToken('t1')
  render(
    <AuthProvider>
      <ExportButton />
    </AuthProvider>,
  )
  return screen.getByRole('button', { name: 'Export as HTML' })
}

describe('ExportButton', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('downloads the file with the token, naming it with the date', async () => {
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

    fireEvent.click(renderSignedIn())

    await waitFor(() => expect(saved).toEqual(['vellichor-bookmarks-2026-01-05.html blob:export']))
    const call = fetch.mock.calls.find(([path]) => path === '/api/bookmarks/export') as unknown as [string, RequestInit]
    expect(new Headers(call[1].headers).get('Authorization')).toBe('Bearer t1')
    expect(await (create.mock.calls[0][0] as Blob).text()).toContain('NETSCAPE')
  })

  it('shows a network error and offers to retry', async () => {
    stubExport(() => Promise.reject(new TypeError('offline')))

    fireEvent.click(renderSignedIn())

    expect(await screen.findByRole('alert')).toHaveTextContent('Cannot reach the server')
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
  })

  it('can be dismissed', async () => {
    stubExport(() => Promise.reject(new TypeError('offline')))

    fireEvent.click(renderSignedIn())
    fireEvent.click(await screen.findByRole('button', { name: 'Dismiss' }))

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it.each([
    ['a sign-out', () => clearToken(), () => new Response(null, { status: 500 })],
    ['another sign-in', () => setToken('t2'), () => new Response(null, { status: 401 })],
  ])('drops the failure of a request that outlived %s', async (_, change, answer) => {
    let respond!: (response: Response) => void
    const fetch = stubExport(() => new Promise<Response>((resolve) => (respond = resolve)))
    fireEvent.click(renderSignedIn())
    await waitFor(() => expect(fetch.mock.calls.some(([path]) => path === '/api/bookmarks/export')).toBe(true))

    act(change)
    await act(async () => respond(answer()))

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Exporting…' })).not.toBeInTheDocument()
  })

  it('explains the sign-out after a refused token, until the next sign-in', async () => {
    stubExport(() => new Response(null, { status: 401 }))

    fireEvent.click(renderSignedIn())

    expect(await screen.findByRole('alert')).toHaveTextContent('Your session has expired')
    expect(getToken()).toBeNull()
    expect(screen.queryByRole('button', { name: 'Export as HTML' })).not.toBeInTheDocument()

    act(() => setToken('t2'))

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
