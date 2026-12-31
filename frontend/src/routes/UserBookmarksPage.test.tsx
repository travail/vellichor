import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { queryClient } from '../api/queryClient'
import { UserBookmarksPage } from './UserBookmarksPage'

function renderAt(path: string) {
  const router = createMemoryRouter([{ path: '/:handle', element: <UserBookmarksPage /> }], {
    initialEntries: [path],
  })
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
    tags: [{ id: `t${n}`, name: `tag${n}` }],
    rate: 4,
    isPublic: true,
    createdAt: '2026-01-02T03:04:05Z',
    updatedAt: '2026-01-02T03:04:05Z',
  }
}

describe('UserBookmarksPage', () => {
  it('lists the public bookmarks and moves between pages', async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ items: [item(1)], total: 21 }))
      .mockResolvedValueOnce(Response.json({ items: [item(21)], total: 21 }))
    vi.stubGlobal('fetch', fetch)
    const router = renderAt('/@alice')

    expect(await screen.findByRole('link', { name: 'Title 1' })).toHaveAttribute('href', 'https://example.com/1')
    expect(screen.getByRole('heading', { name: 'Public bookmarks of @alice' })).toBeInTheDocument()
    expect(screen.getByText('tag1')).toBeInTheDocument()
    expect(fetch.mock.calls[0][0]).toBe('/api/bookmarks/@alice?page=1&limit=20')
    expect(screen.queryByRole('link', { name: /^Edit/ })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('link', { name: 'Next' }))

    expect(await screen.findByRole('link', { name: 'Title 21' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/@alice')
    expect(router.state.location.search).toBe('?page=2')
    expect(screen.getByRole('link', { name: 'Previous' })).toHaveAttribute('href', '/@alice')
  })

  it('encodes a name of an older user that needs it', async () => {
    const fetch = vi.fn().mockResolvedValue(Response.json({ items: [], total: 0 }))
    vi.stubGlobal('fetch', fetch)

    renderAt(`/@${encodeURIComponent('Old User?')}`)

    expect(await screen.findByText('No public bookmarks yet.')).toBeInTheDocument()
    expect(fetch.mock.calls[0][0]).toBe('/api/bookmarks/@Old%20User%3F?page=1&limit=20')
  })

  it('says that there is no such user', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({ message: 'user not found' }, { status: 404 })))

    renderAt('/@nobody')

    expect(await screen.findByRole('heading', { name: 'User not found' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
  })

  it('shows an error and retries', async () => {
    const fetch = vi
      .fn()
      .mockRejectedValueOnce(new TypeError('offline'))
      .mockResolvedValueOnce(Response.json({ items: [item(1)], total: 1 }))
    vi.stubGlobal('fetch', fetch)

    renderAt('/@alice')

    expect(await screen.findByRole('alert')).toHaveTextContent('Cannot reach the server')

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByRole('link', { name: 'Title 1' })).toBeInTheDocument()
  })
})
