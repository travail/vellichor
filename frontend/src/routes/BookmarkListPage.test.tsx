import { QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { queryClient } from '../api/queryClient'
import { ToastProvider } from '../components/ToastProvider'
import { BookmarkListPage } from './BookmarkListPage'

function renderAt(path: string) {
  const router = createMemoryRouter(
    [
      { path: '/', element: <BookmarkListPage /> },
      { path: '/bookmarks/:id', element: <h1>edit</h1> },
    ],
    { initialEntries: [path] },
  )
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return router
}

function item(n: number) {
  return {
    id: `b${n}`,
    page: { id: `p${n}`, url: `https://example.com/${n}`, title: `Title ${n}` },
    tags: [] as { id: string; name: string; createdAt: string; updatedAt: string }[],
    isPublic: false,
    createdAt: '2026-01-02T03:04:05Z',
    updatedAt: '2026-01-02T03:04:05Z',
  }
}

// The page also loads the tags, which are answered apart so that the returned
// mock sees only the calls for the list.
function tagList(names: string[]) {
  return Response.json({ items: names.map((name) => ({ id: name, name })), total: names.length })
}

function stubFetch(
  list: (url: string) => Promise<Response>,
  tags: () => Promise<Response> = () => Promise.resolve(tagList([])),
) {
  vi.stubGlobal('fetch', (url: string) => (url.startsWith('/api/tags') ? tags() : list(url)))
}

type List = { items: ReturnType<typeof item>[]; total: number }

function stubList(...bodies: List[]) {
  const fetch = vi.fn<(url: string) => Promise<Response>>()
  for (const body of bodies) fetch.mockResolvedValueOnce(Response.json(body))
  stubFetch(fetch)
  return fetch
}

// Answers any number of requests, for tests that do not count them.
function stubSameList(body: List, tags: string[] = []) {
  const fetch = vi.fn<(url: string) => Promise<Response>>(() => Promise.resolve(Response.json(body)))
  stubFetch(fetch, () => Promise.resolve(tagList(tags)))
  return fetch
}

const searchBox = () => screen.getByRole('searchbox', { name: 'Search title, description, URL and note' })

describe('BookmarkListPage', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('shows loading and then the empty state', async () => {
    const fetch = stubList({ items: [], total: 0 })

    renderAt('/')

    expect(screen.getByText('Loading…')).toBeInTheDocument()
    expect(await screen.findByText('No bookmarks yet.')).toBeInTheDocument()
    expect(fetch.mock.calls[0][0]).toBe('/api/bookmarks?page=1&limit=20&isArchived=false')
    expect(screen.queryByRole('navigation')).not.toBeInTheDocument()
  })

  it('moves between pages', async () => {
    const fetch = stubList({ items: [item(1)], total: 21 }, { items: [item(21)], total: 21 })
    const router = renderAt('/')

    expect(await screen.findByRole('link', { name: 'Title 1' })).toBeInTheDocument()
    expect(screen.getByText('Page 1 of 2')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Previous' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('link', { name: 'Next' }))

    expect(await screen.findByRole('link', { name: 'Title 21' })).toBeInTheDocument()
    expect(router.state.location.search).toBe('?page=2')
    expect(fetch.mock.calls[1][0]).toBe('/api/bookmarks?page=2&limit=20&isArchived=false')
    expect(screen.getByRole('link', { name: 'Previous' })).toHaveAttribute('href', '/')
  })

  it('links each bookmark to its edit page, remembering the page of the list', async () => {
    stubList({ items: [item(21)], total: 21 })
    const router = createMemoryRouter(
      [
        { path: '/', element: <BookmarkListPage /> },
        { path: '/bookmarks/:id', element: <h1>edit</h1> },
      ],
      { initialEntries: ['/?page=2'] },
    )
    render(
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    )

    fireEvent.click(await screen.findByRole('link', { name: 'Edit Title 21' }))

    expect(await screen.findByRole('heading', { name: 'edit' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/bookmarks/b21')
    expect(router.state.location.state).toEqual({ listSearch: '?page=2' })
  })

  it('offers the first page when the page is past the end', async () => {
    stubList({ items: [], total: 3 })

    renderAt('/?page=9')

    expect(await screen.findByRole('link', { name: 'Go to the first page' })).toBeInTheDocument()
  })

  it.each(['0', '-1', 'x', '1e30'])('treats page=%s as the first page', async (page) => {
    const fetch = stubList({ items: [], total: 0 })

    renderAt(`/?page=${page}`)

    await screen.findByText('No bookmarks yet.')
    expect(fetch.mock.calls[0][0]).toBe('/api/bookmarks?page=1&limit=20&isArchived=false')
  })

  it('shows an error and retries', async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ message: 'boom' }, { status: 500 }))
      .mockResolvedValueOnce(Response.json({ items: [item(1)], total: 1 }))
    stubFetch(fetch)

    renderAt('/')

    expect(await screen.findByRole('alert')).toHaveTextContent('boom')

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByRole('link', { name: 'Title 1' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('searches and filters with the conditions of the URL', async () => {
    const fetch = stubSameList({ items: [item(21)], total: 41 }, ['go', 'web'])

    renderAt('/?q=a+b&tag=go&rate=3&page=2')

    expect(await screen.findByRole('link', { name: 'Title 21' })).toBeInTheDocument()
    expect(fetch.mock.calls[0][0]).toBe('/api/bookmarks?page=2&limit=20&q=a+b&tags=go&rate=3&isArchived=false')
    expect(searchBox()).toHaveValue('a b')
    expect(screen.getByRole('button', { name: 'Remove tag go' })).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Minimum rating' })).toHaveValue('3')
    expect(screen.getByRole('link', { name: 'Previous' })).toHaveAttribute('href', '/?q=a+b&tags=go&rate=3')
    expect(screen.getByRole('link', { name: 'Next' })).toHaveAttribute('href', '/?q=a+b&tags=go&rate=3&page=3')
  })

  it('keeps a tag from the URL in the selected tags when it is absent from listTags', async () => {
    stubSameList({ items: [item(1)], total: 1 }, ['go', 'web'])

    renderAt('/?tag=rust')

    expect(screen.getByRole('button', { name: 'Remove tag rust' })).toBeInTheDocument()
    const tagInput = screen.getByRole('combobox', { name: 'Tags' })
    fireEvent.focus(tagInput)
    expect(await screen.findByRole('option', { name: 'go' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Remove tag rust' })).toBeInTheDocument()
  })

  it('applies the typed text after a pause, and from the first page', async () => {
    const fetch = stubSameList({ items: [item(1)], total: 21 })
    const router = renderAt('/?page=2')

    fireEvent.change(searchBox(), { target: { value: 'g' } })
    fireEvent.change(searchBox(), { target: { value: 'go ' } })

    expect(router.state.location.search).toBe('?page=2')
    await waitFor(() => expect(router.state.location.search).toBe('?q=go'))
    // Typing must not add history entries.
    expect(router.state.historyAction).toBe('REPLACE')
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    expect(searchBox()).toHaveValue('go ')
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      '/api/bookmarks?page=2&limit=20&isArchived=false',
      '/api/bookmarks?page=1&limit=20&q=go&isArchived=false',
    ])
  })

  it('applies the typed text at once on Enter', async () => {
    stubSameList({ items: [], total: 0 })
    const router = renderAt('/')

    fireEvent.change(searchBox(), { target: { value: 'go' } })
    fireEvent.submit(screen.getByRole('search'))

    expect(router.state.location.search).toBe('?q=go')
    expect(router.state.historyAction).toBe('PUSH')
    expect(await screen.findByText('No bookmarks match.')).toBeInTheDocument()
  })

  it('waits for the input method to finish composing', async () => {
    vi.useFakeTimers()
    stubSameList({ items: [], total: 0 })
    const router = renderAt('/')

    fireEvent.compositionStart(searchBox())
    fireEvent.change(searchBox(), { target: { value: 'にほ' } })
    await act(() => vi.advanceTimersByTimeAsync(1000))
    expect(router.state.location.search).toBe('')

    fireEvent.compositionEnd(searchBox())
    await act(() => vi.advanceTimersByTimeAsync(1000))
    expect(new URLSearchParams(router.state.location.search).get('q')).toBe('にほ')
  })

  it('filters by tag and rating at once, and clears all conditions', async () => {
    stubSameList({ items: [item(1)], total: 1 }, ['go'])
    const router = renderAt('/')
    expect(screen.queryByRole('button', { name: 'Clear' })).not.toBeInTheDocument()

    fireEvent.change(searchBox(), { target: { value: 'web' } })
    const tagInput = screen.getByRole('combobox', { name: 'Tags' })
    fireEvent.focus(tagInput)
    fireEvent.mouseDown(await screen.findByRole('option', { name: 'go' }))
    expect(router.state.location.search).toBe('?q=web&tags=go')

    fireEvent.change(screen.getByRole('combobox', { name: 'Minimum rating' }), { target: { value: '4' } })
    expect(router.state.location.search).toBe('?q=web&tags=go&rate=4')
    expect(router.state.historyAction).toBe('PUSH')

    fireEvent.click(screen.getByRole('button', { name: 'Clear' }))
    expect(router.state.location.search).toBe('')
    expect(router.state.historyAction).toBe('PUSH')
    expect(searchBox()).toHaveValue('')
    expect(tagInput).toHaveValue('')
    expect(screen.queryByRole('button', { name: 'Remove tag go' })).not.toBeInTheDocument()
    expect(searchBox()).toHaveFocus()
  })

  it('keeps what is typed while the applied text is still being rendered', async () => {
    // Without act, a keystroke can land between the navigation and its render.
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', false)
    stubSameList({ items: [], total: 0 })
    const router = renderAt('/')
    const box = await screen.findByRole('searchbox')
    let typed = false
    router.subscribe((state) => {
      if (typed || state.location.search !== '?q=go') return
      typed = true
      fireEvent.change(box, { target: { value: 'gol' } })
    })

    fireEvent.change(box, { target: { value: 'go' } })

    await waitFor(() => expect(router.state.location.search).toBe('?q=gol'), { timeout: 2000 })
    expect(box).toHaveValue('gol')
  })

  it('passes the conditions to the edit page, to come back to them', async () => {
    stubSameList({ items: [item(21)], total: 41 })
    const router = renderAt('/?q=go&page=2')

    fireEvent.click(await screen.findByRole('link', { name: 'Edit Title 21' }))

    expect(await screen.findByRole('heading', { name: 'edit' })).toBeInTheDocument()
    expect(router.state.location.state).toEqual({ listSearch: '?q=go&page=2' })
  })

  it('says that the tags failed to load, keeps Retry clickable after blur, and retries them', async () => {
    const tags = vi
      .fn<() => Promise<Response>>()
      .mockResolvedValueOnce(Response.json({ message: 'boom' }, { status: 500 }))
      .mockResolvedValueOnce(tagList(['go']))
    stubFetch(() => Promise.resolve(Response.json({ items: [item(1)], total: 1 })), tags)

    renderAt('/')
    const tagInput = screen.getByRole('combobox', { name: 'Tags' })
    fireEvent.focus(tagInput)

    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
    expect(await screen.findByRole('link', { name: 'Title 1' })).toBeInTheDocument()

    // Simulate real browser blur when moving focus to the Retry button.
    fireEvent.blur(tagInput)
    expect(screen.getByRole('alert')).toHaveTextContent('boom')
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByRole('option', { name: 'go' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('clears the selected tag when clicking the Remove tag button', async () => {
    stubSameList({ items: [item(1)], total: 1 }, ['go'])
    const router = renderAt('/?tags=go')

    fireEvent.click(screen.getByRole('button', { name: 'Remove tag go' }))

    expect(router.state.location.search).toBe('')
    expect(screen.queryByRole('button', { name: 'Remove tag go' })).not.toBeInTheDocument()
  })

  it('follows the URL when it changes from outside', async () => {
    stubSameList({ items: [], total: 0 })
    const router = renderAt('/')

    await act(() => router.navigate('/?q=go'))
    expect(searchBox()).toHaveValue('go')

    await act(() => router.navigate(-1))
    expect(searchBox()).toHaveValue('')
  })

  it.each([
    [`q=${'a'.repeat(201)}`, 'The search text must be at most 200 characters.'],
    [`tags=${'a'.repeat(101)}`, 'Each tag must be at most 100 characters.'],
    [`domain=${'a'.repeat(256)}`, 'The domain must be at most 255 characters.'],
  ])('rejects too long conditions without asking the server (%#)', async (search, message) => {
    const fetch = stubSameList({ items: [], total: 0 })

    renderAt(`/?${search}`)

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('resets metadata polling attempts when moving to another page', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const pendingItem = (n: number) => ({
      ...item(n),
      page: { ...item(n).page, metaStatus: 'pending' as const },
    })
    const fetch = vi.fn<(url: string) => Promise<Response>>((url) => {
      const pageNum = url.includes('page=2') ? 2 : 1
      return Promise.resolve(Response.json({ items: [pendingItem(pageNum)], total: 21 }))
    })
    stubFetch(fetch)

    renderAt('/')
    expect(await screen.findByRole('link', { name: 'Title 1' })).toBeInTheDocument()
    expect(fetch).toHaveBeenCalledTimes(1)

    // Exhaust all 10 polling attempts on page 1.
    for (let i = 0; i < 10; i += 1) {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(3_000)
      })
    }
    expect(fetch).toHaveBeenCalledTimes(11)

    // No further polling on page 1.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6_000)
    })
    expect(fetch).toHaveBeenCalledTimes(11)

    // Move to page 2: polling should reset and resume.
    fireEvent.click(screen.getByRole('link', { name: 'Next' }))
    expect(await screen.findByRole('link', { name: 'Title 2' })).toBeInTheDocument()
    expect(fetch).toHaveBeenCalledTimes(12)

    await act(async () => {
      await vi.advanceTimersByTimeAsync(3_000)
    })
    expect(fetch).toHaveBeenCalledTimes(13)
  })

  it('supports selection mode and bulk tag, visibility, and delete actions', async () => {
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/tags')) return tagList([])
      if (url.startsWith('/api/bookmarks?')) return Response.json({ items: [item(1), item(2)], total: 2 })
      if (url === '/api/bookmarks/bulk/tags' && init?.method === 'POST') {
        return Response.json({ affected: 2 })
      }
      if (url === '/api/bookmarks/bulk/visibility' && init?.method === 'POST') {
        return Response.json({ affected: 2 })
      }
      if (url === '/api/bookmarks/bulk/delete' && init?.method === 'POST') {
        return Response.json({ affected: 2 })
      }
      return Response.json({ message: 'unexpected' }, { status: 500 })
    })
    vi.stubGlobal('fetch', fetchMock)

    renderAt('/')
    await screen.findByRole('link', { name: 'Title 1' })

    fireEvent.click(screen.getByRole('button', { name: 'Select' }))
    fireEvent.click(screen.getByRole('button', { name: 'Select all on page' }))
    expect(screen.getByText('2 selected')).toBeInTheDocument()

    // Apply tags including uncommitted draft text
    fireEvent.change(screen.getByRole('combobox', { name: 'Tags to add' }), { target: { value: 'go' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Tags to remove' }), { target: { value: 'old' } })
    fireEvent.click(screen.getByRole('button', { name: 'Apply tags' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/bookmarks/bulk/tags',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ bookmarkIds: ['b1', 'b2'], addTags: ['go'], removeTags: ['old'] }),
        }),
      )
    })

    // Make public
    fireEvent.click(screen.getByRole('button', { name: 'Select all on page' }))
    fireEvent.click(screen.getByRole('button', { name: 'Make public' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/bookmarks/bulk/visibility',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ bookmarkIds: ['b1', 'b2'], isPublic: true }),
        }),
      )
    })

    // Bulk delete with confirmation
    fireEvent.click(screen.getByRole('button', { name: 'Select all on page' }))
    fireEvent.click(screen.getByRole('button', { name: 'Delete selected' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirm delete (2)' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/bookmarks/bulk/delete',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ bookmarkIds: ['b1', 'b2'] }),
        }),
      )
    })
  })

  it('resets selection and bulk error when navigating to another page', async () => {
    const fetchMock = vi.fn(async (url: string) => {
      if (url.startsWith('/api/tags')) return tagList([])
      if (url.includes('page=2')) return Response.json({ items: [item(2)], total: 25 })
      return Response.json({ items: [item(1)], total: 25 })
    })
    vi.stubGlobal('fetch', fetchMock)

    renderAt('/')
    await screen.findByRole('link', { name: 'Title 1' })

    fireEvent.click(screen.getByRole('button', { name: 'Select' }))
    fireEvent.click(screen.getByRole('button', { name: 'Select all on page' }))
    expect(screen.getByText('1 selected')).toBeInTheDocument()

    // Trigger a client-side bulk error
    fireEvent.click(screen.getByRole('button', { name: 'Apply tags' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Specify at least one tag')

    // Move to page 2: selection and bulk error reset
    fireEvent.click(screen.getByRole('link', { name: 'Next' }))
    await screen.findByRole('link', { name: 'Title 2' })
    expect(screen.getByText('0 selected')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('switches between All, Unread, and Archived tabs while preserving active tab on Clear', async () => {
    const fetchMock = vi.fn(async (url: string) => {
      if (url.startsWith('/api/tags')) return tagList([])
      return Response.json({ items: [], total: 0 })
    })
    vi.stubGlobal('fetch', fetchMock)

    const router = renderAt('/?q=go&page=2')
    expect(await screen.findByText('No bookmarks match.')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith('/api/bookmarks?page=2&limit=20&q=go&isArchived=false', expect.anything())

    fireEvent.click(screen.getByRole('tab', { name: 'Unread' }))
    expect(router.state.location.search).toBe('?tab=unread&q=go')
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/bookmarks?page=1&limit=20&q=go&isRead=false&isArchived=false',
        expect.anything(),
      ),
    )

    fireEvent.click(screen.getByRole('button', { name: 'Clear' }))
    expect(router.state.location.search).toBe('?tab=unread')
    expect(await screen.findByText('No unread bookmarks.')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('tab', { name: 'Archived' }))
    expect(router.state.location.search).toBe('?tab=archived')
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith('/api/bookmarks?page=1&limit=20&isArchived=true', expect.anything()),
    )
    expect(await screen.findByText('No archived bookmarks.')).toBeInTheDocument()
  })

  it('toggles pin, read, and archived status via PATCH /bookmarks/{id}/status', async () => {
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/tags')) return tagList([])
      if (url.startsWith('/api/bookmarks?')) {
        return Response.json({
          items: [{ ...item(1), readAt: null, archivedAt: null, isPinned: false }],
          total: 1,
        })
      }
      if (url === '/api/bookmarks/b1/status' && init?.method === 'PATCH') {
        return Response.json({ ...item(1), readAt: '2026-01-03T00:00:00Z', archivedAt: null, isPinned: true })
      }
      return Response.json({ message: 'unexpected' }, { status: 500 })
    })
    vi.stubGlobal('fetch', fetchMock)

    renderAt('/')
    await screen.findByRole('link', { name: 'Title 1' })

    fireEvent.click(screen.getByRole('button', { name: 'Pin Title 1' }))
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/bookmarks/b1/status',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ isPinned: true }),
        }),
      ),
    )

    fireEvent.click(screen.getByRole('button', { name: 'Mark read Title 1' }))
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/bookmarks/b1/status',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ isRead: true }),
        }),
      ),
    )

    fireEvent.click(screen.getByRole('button', { name: 'Archive Title 1' }))
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/bookmarks/b1/status',
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ isArchived: true }),
        }),
      ),
    )
  })

  it('shows an error toast alert when updating status fails', async () => {
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/tags')) return tagList([])
      if (url.startsWith('/api/bookmarks?')) {
        return Response.json({
          items: [{ ...item(1), readAt: null, archivedAt: null, isPinned: false }],
          total: 1,
        })
      }
      if (url === '/api/bookmarks/b1/status' && init?.method === 'PATCH') {
        return Response.json({ message: 'status update failed' }, { status: 500 })
      }
      return Response.json({ message: 'unexpected' }, { status: 500 })
    })
    vi.stubGlobal('fetch', fetchMock)

    const router = createMemoryRouter([{ path: '/', element: <BookmarkListPage /> }], { initialEntries: ['/'] })
    render(
      <QueryClientProvider client={queryClient}>
        <ToastProvider>
          <RouterProvider router={router} />
        </ToastProvider>
      </QueryClientProvider>,
    )

    fireEvent.click(await screen.findByRole('button', { name: 'Pin Title 1' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('status update failed')
  })

  it('displays singular and plural total bookmark counts', async () => {
    const fetch = stubList({ items: [item(1)], total: 1 }, { items: [item(1), item(2)], total: 45 })
    const router = renderAt('/')

    expect(await screen.findByText('1 bookmark')).toBeInTheDocument()

    await act(() => router.navigate('/?q=many'))
    expect(await screen.findByText('45 bookmarks')).toBeInTheDocument()
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it('supports multi-tag AND/OR, untagged toggle, visibility, metaStatus, domain, and sort', async () => {
    const fetch = stubSameList({ items: [item(1)], total: 1 }, ['go', 'web'])
    const router = renderAt('/?page=2')

    const tagInput = screen.getByRole('combobox', { name: 'Tags' })
    fireEvent.focus(tagInput)
    fireEvent.mouseDown(await screen.findByRole('option', { name: 'go' }))
    fireEvent.focus(tagInput)
    fireEvent.mouseDown(await screen.findByRole('option', { name: 'web' }))

    fireEvent.change(screen.getByRole('combobox', { name: 'Tag match' }), { target: { value: 'or' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Visibility' }), { target: { value: 'true' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Metadata' }), { target: { value: 'failed' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Sort' }), { target: { value: 'rate_desc' } })

    const domainInput = screen.getByLabelText('Domain')
    fireEvent.change(domainInput, { target: { value: 'github.com' } })
    fireEvent.submit(screen.getByRole('search'))

    await waitFor(() => {
      const params = new URLSearchParams(router.state.location.search)
      expect(params.getAll('tags')).toEqual(['go', 'web'])
      expect(params.get('tagMode')).toBe('or')
      expect(params.get('isPublic')).toBe('true')
      expect(params.get('metaStatus')).toBe('failed')
      expect(params.get('domain')).toBe('github.com')
      expect(params.get('sort')).toBe('rate_desc')
      expect(params.get('page')).toBeNull()
    })

    const lastCall = fetch.mock.calls.at(-1)?.[0] ?? ''
    expect(lastCall).toContain('tags=go')
    expect(lastCall).toContain('tags=web')
    expect(lastCall).toContain('tagMode=or')
    expect(lastCall).toContain('isPublic=true')
    expect(lastCall).toContain('metaStatus=failed')
    expect(lastCall).toContain('domain=github.com')
    expect(lastCall).toContain('sort=rate_desc')

    // Enabling "Untagged only" clears selected tags while keeping TagInput usable.
    const untaggedCheckbox = screen.getByRole('checkbox', { name: 'Untagged only' })
    fireEvent.click(untaggedCheckbox)
    expect(untaggedCheckbox).toBeChecked()
    expect(screen.queryByRole('button', { name: 'Remove tag go' })).not.toBeInTheDocument()
    expect(new URLSearchParams(router.state.location.search).get('untagged')).toBe('true')
    expect(tagInput).toBeEnabled()

    // Adding a tag automatically clears "Untagged only".
    fireEvent.focus(tagInput)
    fireEvent.mouseDown(await screen.findByRole('option', { name: 'go' }))
    expect(untaggedCheckbox).not.toBeChecked()
    expect(new URLSearchParams(router.state.location.search).get('untagged')).toBeNull()
  })

  it('filters by clicking a tag on a bookmark item without duplicating or keeping untagged', async () => {
    const taggedItem = {
      ...item(1),
      tags: [{ id: 't1', name: 'go', createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z' }],
    }
    stubSameList({ items: [taggedItem], total: 1 })
    const router = renderAt('/?untagged=true&page=2')

    const tagBtn = await screen.findByRole('button', { name: 'go' })
    fireEvent.click(tagBtn)
    expect(router.state.location.search).toBe('?tags=go')

    // Clicking the same tag again must not duplicate it.
    fireEvent.click(await screen.findByRole('button', { name: 'go' }))
    expect(router.state.location.search).toBe('?tags=go')
  })

  it('focuses search input on "/" outside editable fields', async () => {
    stubSameList({ items: [], total: 0 })
    renderAt('/')

    const input = searchBox()
    expect(input).not.toHaveFocus()

    // Inside a select, "/" should not steal focus.
    const sortSelect = screen.getByRole('combobox', { name: 'Sort' })
    sortSelect.focus()
    fireEvent.keyDown(sortSelect, { key: '/' })
    expect(input).not.toHaveFocus()

    // With modifier key, "/" should not steal focus.
    fireEvent.keyDown(window, { key: '/', ctrlKey: true })
    expect(input).not.toHaveFocus()

    // On document body, "/" focuses the search box and calls preventDefault.
    const ev = new KeyboardEvent('keydown', { key: '/', cancelable: true, bubbles: true })
    document.body.dispatchEvent(ev)
    expect(ev.defaultPrevented).toBe(true)
    expect(input).toHaveFocus()
  })
})
