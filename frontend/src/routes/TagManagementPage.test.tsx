import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { createQueryClient } from '../api/queryClient'
import { TagManagementPage } from './TagManagementPage'

const sampleTags = [
  {
    id: 't1',
    name: 'go',
    bookmarkCount: 3,
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
  },
  {
    id: 't2',
    name: 'a&b,c',
    bookmarkCount: 1,
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
  },
]

function renderPage() {
  const client = createQueryClient()
  const router = createMemoryRouter([{ path: '/tags', element: <TagManagementPage /> }], {
    initialEntries: ['/tags'],
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

describe('TagManagementPage', () => {
  it('renders managed tags with encoded links and usage counts', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Response.json({ items: sampleTags, total: sampleTags.length })),
    )

    renderPage()

    expect(await screen.findByRole('link', { name: 'go' })).toHaveAttribute('href', '/?tags=go')
    expect(screen.getByText('3 bookmarks')).toBeInTheDocument()
    const specialLink = screen.getByRole('link', { name: 'a&b,c' })
    expect(specialLink.getAttribute('href')).toBe('/?tags=a%26b%2Cc')
    expect(screen.getByText('1 bookmark')).toBeInTheDocument()
  })

  it('supports renaming, merging, and deleting tags', async () => {
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/tags/manage')) {
        return Response.json({ items: sampleTags, total: sampleTags.length })
      }
      if (url === '/api/tags/t1' && init?.method === 'PATCH') {
        return Response.json({ ...sampleTags[0], name: 'golang' })
      }
      if (url === '/api/tags/merge' && init?.method === 'POST') {
        return Response.json({ ...sampleTags[0], name: 'lang', bookmarkCount: 4 })
      }
      if (url === '/api/tags/t2' && init?.method === 'DELETE') {
        return new Response(null, { status: 204 })
      }
      return Response.json({ message: 'unexpected' }, { status: 500 })
    })
    vi.stubGlobal('fetch', fetchMock)

    renderPage()
    await screen.findByRole('link', { name: 'go' })

    // Rename
    fireEvent.click(screen.getAllByRole('button', { name: 'Rename' })[0])
    const renameInput = screen.getByRole('textbox', { name: 'New name for go' })
    fireEvent.change(renameInput, { target: { value: 'golang' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/tags/t1',
        expect.objectContaining({ method: 'PATCH', body: JSON.stringify({ name: 'golang' }) }),
      )
    })

    // Merge
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select tag go' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select tag a&b,c' }))
    fireEvent.change(screen.getByLabelText('Merge into tag name'), { target: { value: 'lang' } })
    fireEvent.click(screen.getByRole('button', { name: 'Merge tags' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/tags/merge',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ sourceTagIds: ['t1', 't2'], targetName: 'lang' }),
        }),
      )
    })

    // Delete
    fireEvent.click(screen.getAllByRole('button', { name: 'Delete' })[1])
    fireEvent.click(screen.getByRole('button', { name: 'Confirm delete' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith('/api/tags/t2', expect.objectContaining({ method: 'DELETE' }))
    })
  })

  it('shows merge hint on 409 conflict during rename', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url.startsWith('/api/tags/manage')) {
          return Response.json({ items: sampleTags, total: sampleTags.length })
        }
        if (url === '/api/tags/t1' && init?.method === 'PATCH') {
          return Response.json({ message: 'tag name is already in use' }, { status: 409 })
        }
        return Response.json({ message: 'unexpected' }, { status: 500 })
      }),
    )

    renderPage()
    await screen.findByRole('link', { name: 'go' })

    fireEvent.click(screen.getAllByRole('button', { name: 'Rename' })[0])
    fireEvent.change(screen.getByRole('textbox', { name: 'New name for go' }), { target: { value: 'a&b,c' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('use Merge instead')
  })
})
