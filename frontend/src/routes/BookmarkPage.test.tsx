import { QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Bookmark } from '../api/bookmarks'
import { queryClient } from '../api/queryClient'
import { bookmarkKeys } from '../api/queryKeys'
import { AuthContext, type AuthState } from '../auth/auth-context'
import { ToastProvider } from '../components/ToastProvider'
import { BookmarkPage } from './BookmarkPage'

const time = '2026-01-02T03:04:05Z'
const bookmark: Bookmark = {
  id: 'b1',
  page: { id: 'p1', url: 'https://example.com/a', title: 'An example' },
  tags: [
    { id: 't1', name: 'go', createdAt: time, updatedAt: time },
    { id: 't2', name: 'a,b', createdAt: time, updatedAt: time },
  ],
  rate: 4,
  note: 'Read later',
  isPublic: false,
  createdAt: time,
  updatedAt: time,
}

const auth: AuthState = { status: 'signed-in', user: { id: 'u1', name: 'tester', createdAt: time, updatedAt: time } }

function renderPage(...responses: (Response | Error)[]) {
  const fetch = vi.fn()
  for (const response of responses) {
    if (response instanceof Error) fetch.mockRejectedValueOnce(response)
    else fetch.mockResolvedValueOnce(response)
  }
  vi.stubGlobal('fetch', fetch)
  const router = createMemoryRouter(
    [
      { path: '/', element: <h1>list</h1> },
      { path: '/bookmarks/:id', element: <BookmarkPage /> },
      { path: '/other', element: <h1>other</h1> },
    ],
    { initialEntries: [{ pathname: '/bookmarks/b1', state: { listSearch: '?page=2' } }] },
  )
  render(
    <QueryClientProvider client={queryClient}>
      <AuthContext.Provider
        value={{ auth, signIn: vi.fn(), updateUser: vi.fn(), clearSession: vi.fn(), signOut: vi.fn(), retry: vi.fn() }}
      >
        <ToastProvider>
          <RouterProvider router={router} />
        </ToastProvider>
      </AuthContext.Provider>
    </QueryClientProvider>,
  )
  return { fetch, router }
}

afterEach(() => {
  vi.useRealTimers()
})

const found = () => Response.json(bookmark)
const noContent = () => new Response(null, { status: 204 })

const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const fill = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
const loaded = () => screen.findByRole('button', { name: 'Save' })

describe('BookmarkPage', () => {
  it('shows the bookmark in the form', async () => {
    const { fetch } = renderPage(found())

    await loaded()

    expect(fetch.mock.calls[0][0]).toBe('/api/bookmarks/b1')
    expect(screen.getByRole('heading', { name: 'An example' })).toBeInTheDocument()
    expect(screen.getByText('go')).toBeInTheDocument()
    expect(screen.getByText('a,b')).toBeInTheDocument()
    expect(screen.getByLabelText('Rating')).toHaveValue('4')
    expect(screen.getByLabelText(/^Memo/)).toHaveValue('Read later')
    expect(screen.getByLabelText('Public')).not.toBeChecked()
  })

  it('saves the changes and goes back to the same page of the list', async () => {
    const { fetch, router } = renderPage(found(), found())
    await loaded()

    click('Remove tag go')
    click('Remove tag a,b')
    const tagInput = screen.getByLabelText('Tags')
    fireEvent.change(tagInput, { target: { value: 'web' } })
    fireEvent.keyDown(tagInput, { key: 'Enter' })
    fireEvent.change(tagInput, { target: { value: 'tools' } })
    fireEvent.keyDown(tagInput, { key: 'Enter' })
    fill('Rating', '')
    fill(/^Memo/, '')
    click('Save')

    expect(await screen.findByRole('heading', { name: 'list' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Bookmark updated.')
    expect(router.state.location.search).toBe('?page=2')
    const [path, init] = fetch.mock.calls[1]
    expect(path).toBe('/api/bookmarks/b1')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(init.body)).toEqual({
      url: 'https://example.com/a',
      tags: ['web', 'tools'],
      rate: null,
      note: null,
      customTitle: null,
      customDescription: null,
      isPublic: false,
    })
  })

  it('commits an uncommitted draft tag on save while preserving comma-containing tags', async () => {
    const { fetch } = renderPage(found(), found())
    await loaded()

    fill('Tags', 'x,y')
    fireEvent.click(screen.getByLabelText('Public'))
    click('Save')

    await screen.findByRole('heading', { name: 'list' })
    expect(JSON.parse(fetch.mock.calls[1][1].body)).toMatchObject({ tags: ['go', 'a,b', 'x,y'], isPublic: true })
  })

  it('shows the public page only while Public is checked', async () => {
    renderPage(found())
    await loaded()
    const url = `${window.location.origin}/@tester`

    expect(screen.queryByRole('link', { name: url })).not.toBeInTheDocument()

    fireEvent.click(screen.getByLabelText('Public'))

    expect(screen.getByRole('link', { name: url })).toHaveAttribute('href', '/@tester')
    expect(screen.getByRole('link', { name: url })).toHaveAttribute('target', '_blank')
    const pageLink = screen.getByRole('link', { name: 'https://example.com/a' })
    expect(pageLink).toHaveAttribute('target', '_blank')
    expect(pageLink).toHaveAttribute('rel', 'noopener noreferrer')
  })

  it('does not render non-http(s) URLs as links', async () => {
    renderPage(
      Response.json({
        ...bookmark,
        page: { ...bookmark.page, url: 'javascript:alert(1)', title: 'Suspicious' },
      }),
    )
    await loaded()

    expect(screen.queryByRole('link', { name: 'javascript:alert(1)' })).not.toBeInTheDocument()
    expect(screen.getByText('javascript:alert(1)')).toBeInTheDocument()
  })

  it('rejects input the backend would refuse without sending it', async () => {
    const { fetch } = renderPage(found())
    await loaded()

    fill(/^Memo/, 'x'.repeat(2001))
    click('Save')

    expect(screen.getByRole('alert')).toHaveTextContent('at most 2000')
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['a 400', Response.json({ message: 'url cannot be changed' }, { status: 400 }), 'url cannot be changed'],
    ['a 404', Response.json({ message: 'bookmark not found' }, { status: 404 }), 'This bookmark no longer exists.'],
    ['a network error', new TypeError('offline'), 'Cannot reach the server'],
  ])('shows %s on save, keeps the input and can try again', async (_, failure, message) => {
    renderPage(found(), failure, found())
    await loaded()

    fill(/^Memo/, 'changed')
    click('Save')

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(screen.getByLabelText(/^Memo/)).toHaveValue('changed')

    click('Save')

    expect(await screen.findByRole('heading', { name: 'list' })).toBeInTheDocument()
  })

  it('deletes only after a confirmation', async () => {
    const { fetch, router } = renderPage(found(), noContent())
    await loaded()

    click('Delete')
    expect(screen.getByRole('alertdialog')).toHaveTextContent('Delete this bookmark?')
    click('Keep')
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete' })).toHaveFocus()

    click('Delete')
    fireEvent.keyDown(screen.getByRole('button', { name: 'Keep' }), { key: 'Escape' })
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete' })).toHaveFocus()
    expect(fetch).toHaveBeenCalledTimes(1)

    click('Delete')
    click('Delete bookmark')

    expect(await screen.findByRole('heading', { name: 'list' })).toBeInTheDocument()
    expect(router.state.location.search).toBe('?page=2')
    expect(router.state.historyAction).toBe('REPLACE')
    expect(fetch.mock.calls[1][1].method).toBe('DELETE')
  })

  it('shows a failed delete and can try again', async () => {
    renderPage(found(), Response.json({ message: 'boom' }, { status: 500 }), noContent())
    await loaded()

    click('Delete')
    click('Delete bookmark')

    expect(await screen.findByRole('alert')).toHaveTextContent('boom')

    click('Delete bookmark')

    expect(await screen.findByRole('heading', { name: 'list' })).toBeInTheDocument()
  })

  it('does not pull a user who has left the page back to the list, but still updates caches', async () => {
    const listKey = bookmarkKeys.list({
      page: 1,
      limit: 20,
      q: '',
      tags: [],
      tagMode: 'and',
      domain: '',
      sort: 'created_desc',
    })
    queryClient.setQueryData(listKey, { items: [], total: 0 })
    const { fetch, router } = renderPage(found())
    await loaded()
    let respond: (response: Response) => void = () => {}
    fetch.mockReturnValue(new Promise<Response>((resolve) => (respond = resolve)))

    click('Save')

    expect(await screen.findByRole('button', { name: 'Saving…' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled()
    expect(screen.queryByRole('link', { name: 'Cancel' })).not.toBeInTheDocument()

    await act(() => router.navigate('/other'))
    await act(async () => {
      respond(found())
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(router.state.location.pathname).toBe('/other')
    expect(queryClient.getQueryState(listKey)?.isInvalidated).toBe(true)
    expect(queryClient.getQueryData(bookmarkKeys.detail('b1'))).toEqual(bookmark)
  })

  it.each([
    [404, { message: 'bookmark not found' }],
    [400, { message: 'invalid id', code: 'invalid_request' }],
  ])('says on a %i that there is no such bookmark, without offering a retry', async (status, body) => {
    renderPage(Response.json(body, { status }))

    expect(await screen.findByRole('alert')).toHaveTextContent('bookmark not found')
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to bookmarks' })).toHaveAttribute('href', '/?page=2')
  })

  it('retries a failed load', async () => {
    renderPage(new TypeError('offline'), found())

    expect(await screen.findByRole('alert')).toHaveTextContent('Cannot reach the server')

    click('Retry')

    expect(await loaded()).toBeInTheDocument()
  })

  it('saves customTitle and customDescription overrides', async () => {
    const { fetch } = renderPage(found(), found())
    await loaded()

    fill(/^Title/, 'My Custom Title')
    fill(/^Description/, 'Line 1\nLine 2')
    click('Save')

    await screen.findByRole('heading', { name: 'list' })
    expect(JSON.parse(fetch.mock.calls[1][1].body)).toMatchObject({
      customTitle: 'My Custom Title',
      customDescription: 'Line 1\nLine 2',
    })
  })

  it('schedules metadata refresh without leaving the page or sending an extra GET', async () => {
    const pendingBookmark: Bookmark = {
      ...bookmark,
      page: { ...bookmark.page, metaStatus: 'pending' },
    }
    const { fetch, router } = renderPage(found(), Response.json(pendingBookmark))
    await loaded()

    click('Refresh metadata')

    expect(await screen.findByRole('status')).toHaveTextContent('Metadata refresh scheduled.')
    expect(router.state.location.pathname).toBe('/bookmarks/b1')
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(fetch.mock.calls[1][0]).toBe('/api/bookmarks/b1/refresh-meta')
    expect(fetch.mock.calls[1][1].method).toBe('POST')
  })

  it('polls while metadata is pending and stops once fetched', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const pendingBookmark: Bookmark = {
      ...bookmark,
      page: { ...bookmark.page, metaStatus: 'pending' },
    }
    const fetchedBookmark: Bookmark = {
      ...bookmark,
      page: { ...bookmark.page, metaStatus: 'fetched', title: 'Fetched title' },
    }
    const { fetch } = renderPage(Response.json(pendingBookmark), Response.json(fetchedBookmark))
    await loaded()
    expect(fetch).toHaveBeenCalledTimes(1)

    await act(async () => {
      await vi.advanceTimersByTimeAsync(3_000)
    })
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(screen.getByRole('heading', { name: 'Fetched title' })).toBeInTheDocument()

    await act(async () => {
      await vi.advanceTimersByTimeAsync(6_000)
    })
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it('stops polling when unmounted while metadata is pending', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const pendingBookmark: Bookmark = {
      ...bookmark,
      page: { ...bookmark.page, metaStatus: 'pending' },
    }
    const { fetch, router } = renderPage(Response.json(pendingBookmark))
    await loaded()
    expect(fetch).toHaveBeenCalledTimes(1)

    await act(() => router.navigate('/other'))
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6_000)
    })
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('traps focus inside the delete confirmation dialog and guards when buttons are disabled', async () => {
    let resolveDelete: (response: Response) => void = () => {}
    const { fetch } = renderPage(found())
    await loaded()
    fetch.mockReturnValueOnce(new Promise<Response>((resolve) => (resolveDelete = resolve)))

    click('Delete')
    const dialog = screen.getByRole('alertdialog')
    expect(dialog).toHaveAttribute('aria-modal', 'true')
    const keep = screen.getByRole('button', { name: 'Keep' })
    const confirmDelete = screen.getByRole('button', { name: 'Delete bookmark' })
    expect(keep).toHaveFocus()

    fireEvent.keyDown(keep, { key: 'Tab' })
    expect(confirmDelete).toHaveFocus()
    fireEvent.keyDown(confirmDelete, { key: 'Tab', shiftKey: true })
    expect(keep).toHaveFocus()

    click('Delete bookmark')
    const deleting = await screen.findByRole('button', { name: 'Deleting…' })
    expect(deleting).toBeDisabled()
    const event = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true })
    document.dispatchEvent(event)
    expect(event.defaultPrevented).toBe(true)

    await act(async () => {
      resolveDelete(noContent())
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  })

  it('warns before leaving with unsaved changes', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const { router } = renderPage(found())
    await loaded()

    fill(/^Memo/, 'unsaved change')
    await act(() => router.navigate('/other'))
    expect(confirmSpy).toHaveBeenCalledTimes(1)
    expect(router.state.location.pathname).toBe('/bookmarks/b1')

    await act(() => router.navigate('/other'))
    expect(confirmSpy).toHaveBeenCalledTimes(2)
    expect(router.state.location.pathname).toBe('/other')
    confirmSpy.mockRestore()
  })

  it('shows inline field errors linked via aria-describedby for multiple invalid fields', async () => {
    const { fetch } = renderPage(found())
    await loaded()

    fill(/^Title/, 'x'.repeat(256))
    fill(/^Memo/, 'x'.repeat(2001))
    click('Save')

    expect(screen.getByLabelText(/^Title/)).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText(/^Title/)).toHaveAccessibleDescription('The title must be at most 255 characters.')
    expect(screen.getByLabelText(/^Memo/)).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText(/^Memo/)).toHaveAccessibleDescription('The memo must be at most 2000 characters.')
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('does not show the loading skeleton while refetching existing bookmark data', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const pendingBookmark: Bookmark = {
      ...bookmark,
      page: { ...bookmark.page, metaStatus: 'pending' },
    }
    let resolveRefetch: (response: Response) => void = () => {}
    const { fetch } = renderPage(Response.json(pendingBookmark))
    await loaded()

    fetch.mockReturnValueOnce(new Promise<Response>((resolve) => (resolveRefetch = resolve)))
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3_000)
    })

    expect(fetch).toHaveBeenCalledTimes(2)
    expect(screen.queryByLabelText('Loading…')).not.toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'An example' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument()

    await act(async () => {
      resolveRefetch(Response.json({ ...bookmark, page: { ...bookmark.page, metaStatus: 'fetched' } }))
      await Promise.resolve()
    })
  })
})
