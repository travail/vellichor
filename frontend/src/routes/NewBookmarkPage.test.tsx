import { QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { queryClient } from '../api/queryClient'
import { bookmarkKeys } from '../api/queryKeys'
import { AuthContext, type AuthState } from '../auth/auth-context'
import { ToastProvider } from '../components/ToastProvider'
import { NewBookmarkPage } from './NewBookmarkPage'

const signedInAuth: AuthState = {
  status: 'signed-in',
  user: { id: 'u1', name: 'tester', createdAt: '2026-01-02T03:04:05Z', updatedAt: '2026-01-02T03:04:05Z' },
}

function renderPage(response?: Response, initialEntry = '/bookmarks/new') {
  const fetch = vi.fn().mockResolvedValue(response)
  vi.stubGlobal('fetch', fetch)
  const router = createMemoryRouter(
    [
      { path: '/', element: <h1>list</h1> },
      { path: '/bookmarks/new', element: <NewBookmarkPage /> },
      { path: '/bookmarks/:id', element: <h1>existing bookmark</h1> },
      { path: '/other', element: <h1>other</h1> },
    ],
    { initialEntries: [initialEntry] },
  )
  render(
    <QueryClientProvider client={queryClient}>
      <AuthContext.Provider
        value={{
          auth: signedInAuth,
          signIn: vi.fn(),
          updateUser: vi.fn(),
          clearSession: vi.fn(),
          signOut: vi.fn(),
          retry: vi.fn(),
        }}
      >
        <ToastProvider>
          <RouterProvider router={router} />
        </ToastProvider>
      </AuthContext.Provider>
    </QueryClientProvider>,
  )
  return { fetch, router }
}

function fill(label: string | RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

function save() {
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
}

describe('NewBookmarkPage', () => {
  it('sends the input including comma-containing tags and goes back to the list', async () => {
    const { fetch } = renderPage(Response.json({}, { status: 201 }))

    fill('URL', ' https://example.com/a ')
    const tagInput = screen.getByLabelText('Tags')
    fireEvent.change(tagInput, { target: { value: 'go' } })
    fireEvent.keyDown(tagInput, { key: 'Enter' })
    fireEvent.change(tagInput, { target: { value: 'a,b' } })
    fireEvent.keyDown(tagInput, { key: 'Enter' })
    fill('Rating', '4')
    fill(/^Memo/, 'Read later')
    fireEvent.click(screen.getByLabelText('Public'))
    save()

    expect(await screen.findByRole('heading', { name: 'list' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Bookmark saved.')
    const [path, init] = fetch.mock.calls[0]
    expect(path).toBe('/api/bookmarks')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body)).toEqual({
      url: 'https://example.com/a',
      customTitle: null,
      tags: ['go', 'a,b'],
      rate: 4,
      note: 'Read later',
      isPublic: true,
    })
  })

  it('sends only the URL by default', async () => {
    const { fetch } = renderPage(Response.json({}, { status: 201 }))

    fill('URL', 'https://example.com/a')
    save()

    await screen.findByRole('heading', { name: 'list' })
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({
      url: 'https://example.com/a',
      customTitle: null,
      tags: [],
      rate: null,
      note: null,
      isPublic: false,
    })
  })

  it('prefills URL and sanitized title from query parameters', async () => {
    const longEmojiTitle = '  Hello\n\tWorld ' + '😀'.repeat(260)
    const entry = `/bookmarks/new?url=${encodeURIComponent('https://example.com/from-query')}&title=${encodeURIComponent(longEmojiTitle)}`
    const { fetch } = renderPage(Response.json({}, { status: 201 }), entry)

    expect(screen.getByLabelText('URL')).toHaveValue('https://example.com/from-query')
    const titleInput = screen.getByLabelText(/^Title/) as HTMLInputElement
    expect([...titleInput.value]).toHaveLength(255)
    expect(titleInput.value.startsWith('Hello World ')).toBe(true)

    save()

    await screen.findByRole('heading', { name: 'list' })
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({
      url: 'https://example.com/from-query',
      customTitle: titleInput.value,
      tags: [],
      rate: null,
      note: null,
      isPublic: false,
    })
  })

  it('ignores non-http(s) url query parameters', () => {
    const entry = `/bookmarks/new?url=${encodeURIComponent('javascript:alert(1)')}&title=${encodeURIComponent('Safe Title')}`
    renderPage(undefined, entry)

    expect(screen.getByLabelText('URL')).toHaveValue('')
    expect(screen.getByLabelText(/^Title/)).toHaveValue('Safe Title')
  })

  it('shows the public page hint only while Public is checked', () => {
    renderPage()
    const url = `${window.location.origin}/@tester`

    expect(screen.queryByRole('link', { name: url })).not.toBeInTheDocument()

    fireEvent.click(screen.getByLabelText('Public'))

    expect(screen.getByRole('link', { name: url })).toHaveAttribute('href', '/@tester')
    expect(screen.getByRole('link', { name: url })).toHaveAttribute('target', '_blank')

    fireEvent.click(screen.getByLabelText('Public'))

    expect(screen.queryByRole('link', { name: url })).not.toBeInTheDocument()
  })

  it('does not pull a user who has left the form back to the list, but still invalidates caches', async () => {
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
    const { fetch, router } = renderPage()
    let respond: (response: Response) => void = () => {}
    fetch.mockReturnValue(new Promise<Response>((resolve) => (respond = resolve)))

    fill('URL', 'https://example.com/a')
    save()

    expect(await screen.findByRole('button', { name: 'Saving…' })).toBeDisabled()
    expect(screen.queryByRole('link', { name: 'Cancel' })).not.toBeInTheDocument()

    await act(() => router.navigate('/other'))
    await act(async () => {
      respond(Response.json({}, { status: 201 }))
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(router.state.location.pathname).toBe('/other')
    expect(queryClient.getQueryState(listKey)?.isInvalidated).toBe(true)
  })

  it.each([
    ['URL', '', 'starts with http'],
    ['URL', 'example.com', 'starts with http'],
    ['URL', 'ftp://example.com/', 'starts with http'],
    [/^Tags/, 'x'.repeat(101), 'at most 100'],
    [/^Memo/, 'x'.repeat(2001), 'at most 2000'],
  ])('rejects %s %j without calling the API', (label, value, message) => {
    const { fetch } = renderPage()

    fill('URL', 'https://example.com/a')
    fill(label, value)
    save()

    expect(screen.getByRole('alert')).toHaveTextContent(message)
    expect(fetch).not.toHaveBeenCalled()
  })

  it.each([
    [409, { message: 'url already bookmarked' }, 'You have already bookmarked this URL.'],
    [400, { message: 'url must be an absolute http or https URL' }, 'url must be an absolute http or https URL'],
    [400, { message: 'invalid request body', code: 'invalid_request' }, 'invalid request body'],
  ])('shows a %i response and keeps the input', async (status, body, message) => {
    const { router } = renderPage(Response.json(body, { status }))

    fill('URL', 'https://example.com/a')
    save()

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(screen.getByLabelText('URL')).toHaveValue('https://example.com/a')
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
    expect(router.state.location.pathname).toBe('/bookmarks/new')
    expect(screen.queryByRole('link', { name: 'Open existing bookmark' })).not.toBeInTheDocument()
  })

  it('shows a link to the existing bookmark on 409 with existingBookmarkId', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValueOnce(true)
    const { router } = renderPage(
      Response.json(
        { message: 'url already bookmarked', code: 'conflict', existingBookmarkId: 'b-existing' },
        { status: 409 },
      ),
    )

    fill('URL', 'https://example.com/a')
    save()

    expect(await screen.findByRole('alert')).toHaveTextContent('You have already bookmarked this URL.')
    const link = screen.getByRole('link', { name: 'Open existing bookmark' })
    expect(link).toHaveAttribute('href', '/bookmarks/b-existing')

    fireEvent.click(link)
    expect(confirmSpy).toHaveBeenCalledTimes(1)
    expect(await screen.findByRole('heading', { name: 'existing bookmark' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/bookmarks/b-existing')
    confirmSpy.mockRestore()
  })

  it('warns before leaving with unsaved changes', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const { router } = renderPage()

    fill('URL', 'https://example.com/draft')
    await act(() => router.navigate('/other'))
    expect(confirmSpy).toHaveBeenCalledTimes(1)
    expect(router.state.location.pathname).toBe('/bookmarks/new')

    await act(() => router.navigate('/other'))
    expect(confirmSpy).toHaveBeenCalledTimes(2)
    expect(router.state.location.pathname).toBe('/other')
    confirmSpy.mockRestore()
  })

  it('links multiple inline errors via aria-describedby', () => {
    const { fetch } = renderPage()

    fill('URL', 'ftp://example.com/')
    fill(/^Memo/, 'x'.repeat(2001))
    save()

    expect(screen.getByLabelText('URL')).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText('URL')).toHaveAccessibleDescription('Enter a URL that starts with http:// or https://.')
    expect(screen.getByLabelText(/^Memo/)).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText(/^Memo/)).toHaveAccessibleDescription('The memo must be at most 2000 characters.')
    expect(fetch).not.toHaveBeenCalled()
  })
})
