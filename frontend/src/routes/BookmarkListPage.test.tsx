import { fireEvent, render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { BookmarkListPage } from './BookmarkListPage'

function renderAt(path: string) {
  const router = createMemoryRouter([{ path: '/', element: <BookmarkListPage /> }], { initialEntries: [path] })
  render(<RouterProvider router={router} />)
  return router
}

function item(n: number) {
  return {
    id: `b${n}`,
    page: { id: `p${n}`, url: `https://example.com/${n}`, title: `Title ${n}` },
    tags: [],
    isPublic: false,
    createdAt: '2026-01-02T03:04:05Z',
    updatedAt: '2026-01-02T03:04:05Z',
  }
}

function stubList(...bodies: { items: ReturnType<typeof item>[]; total: number }[]) {
  const fetch = vi.fn()
  for (const body of bodies) fetch.mockResolvedValueOnce(Response.json(body))
  vi.stubGlobal('fetch', fetch)
  return fetch
}

describe('BookmarkListPage', () => {
  it('shows loading and then the empty state', async () => {
    const fetch = stubList({ items: [], total: 0 })

    renderAt('/')

    expect(screen.getByText('Loading…')).toBeInTheDocument()
    expect(await screen.findByText('No bookmarks yet.')).toBeInTheDocument()
    expect(fetch.mock.calls[0][0]).toBe('/api/bookmarks?page=1&limit=20')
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
    expect(fetch.mock.calls[1][0]).toBe('/api/bookmarks?page=2&limit=20')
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
    render(<RouterProvider router={router} />)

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
    expect(fetch.mock.calls[0][0]).toBe('/api/bookmarks?page=1&limit=20')
  })

  it('shows an error and retries', async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ message: 'boom' }, { status: 500 }))
      .mockResolvedValueOnce(Response.json({ items: [item(1)], total: 1 }))
    vi.stubGlobal('fetch', fetch)

    renderAt('/')

    expect(await screen.findByRole('alert')).toHaveTextContent('boom')

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByRole('link', { name: 'Title 1' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
