import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../auth/AuthProvider'
import { ExportButton } from './ExportButton'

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
      <ExportButton />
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

  it('shows a network error and offers to retry', async () => {
    stubExport(() => Promise.reject(new TypeError('offline')))

    fireEvent.click(await renderSignedIn())

    expect(await screen.findByRole('alert')).toHaveTextContent('Cannot reach the server')
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
  })

  it('can be dismissed', async () => {
    stubExport(() => Promise.reject(new TypeError('offline')))

    fireEvent.click(await renderSignedIn())
    fireEvent.click(await screen.findByRole('button', { name: 'Dismiss' }))

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('explains the sign-out after a refused session', async () => {
    stubExport(() => new Response(null, { status: 401 }))

    fireEvent.click(await renderSignedIn())

    expect(await screen.findByRole('alert')).toHaveTextContent('Your session has expired')
    expect(screen.queryByRole('button', { name: 'Export as HTML' })).not.toBeInTheDocument()
  })
})
