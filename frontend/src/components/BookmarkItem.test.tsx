import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Bookmark } from '../api/bookmarks'
import { BookmarkItem } from './BookmarkItem'

const bookmark: Bookmark = {
  id: 'b1',
  page: { id: 'p1', url: 'https://example.com/a', title: 'An example' },
  tags: [{ id: 't1', name: 'go', createdAt: '2026-01-02T03:04:05Z', updatedAt: '2026-01-02T03:04:05Z' }],
  rate: 4,
  note: 'Read later',
  isPublic: true,
  createdAt: '2026-01-02T03:04:05Z',
  updatedAt: '2026-01-02T03:04:05Z',
}

describe('BookmarkItem', () => {
  it('shows every field', () => {
    render(<BookmarkItem bookmark={bookmark} />)

    const link = screen.getByRole('link', { name: 'An example' })
    expect(link).toHaveAttribute('href', 'https://example.com/a')
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    expect(screen.getByText('https://example.com/a')).toBeInTheDocument()
    expect(screen.getByRole('list', { name: 'Tags' })).toHaveTextContent('go')
    expect(screen.getByRole('img', { name: 'Rated 4 out of 5' })).toHaveTextContent('★★★★☆')
    expect(screen.getByText('Read later')).toBeInTheDocument()
    expect(screen.getByText('Public')).toBeInTheDocument()
    expect(document.querySelector('time')).toHaveAttribute('datetime', bookmark.createdAt)
  })

  it('falls back to the URL and omits what is not set', () => {
    render(
      <BookmarkItem
        bookmark={{
          ...bookmark,
          page: { ...bookmark.page, title: null },
          tags: [],
          rate: null,
          note: null,
          isPublic: false,
        }}
      />,
    )

    expect(screen.getByRole('link', { name: 'https://example.com/a' })).toBeInTheDocument()
    expect(screen.getAllByText('https://example.com/a')).toHaveLength(1)
    expect(screen.queryByRole('list')).not.toBeInTheDocument()
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
    expect(screen.getByText('Private')).toBeInTheDocument()
  })

  it('shows favicon, description, customTitle override, and optional pending status', () => {
    const { rerender } = render(
      <BookmarkItem
        showMetaStatus
        bookmark={{
          ...bookmark,
          customTitle: 'Custom title',
          customDescription: 'Custom description',
          page: {
            ...bookmark.page,
            description: 'Fetched description',
            faviconUrl: 'https://example.com/favicon.png',
            metaStatus: 'pending',
          },
        }}
      />,
    )

    expect(screen.getByRole('link', { name: 'Custom title' })).toBeInTheDocument()
    expect(screen.getByText('Custom description')).toBeInTheDocument()
    expect(screen.getByText('Fetching metadata…')).toBeInTheDocument()
    const favicon = document.querySelector('img[src="https://example.com/favicon.png"]')
    expect(favicon).toHaveAttribute('alt', '')
    expect(favicon).toHaveAttribute('width', '16')
    expect(favicon).toHaveAttribute('height', '16')

    rerender(
      <BookmarkItem
        bookmark={{
          ...bookmark,
          page: { ...bookmark.page, metaStatus: 'pending' },
        }}
      />,
    )
    expect(screen.queryByText('Fetching metadata…')).not.toBeInTheDocument()
  })

  it('does not render non-http(s) URLs as links', () => {
    render(
      <BookmarkItem
        bookmark={{
          ...bookmark,
          page: { ...bookmark.page, url: 'javascript:alert(1)', title: 'Suspicious' },
        }}
      />,
    )

    expect(screen.queryByRole('link', { name: 'Suspicious' })).not.toBeInTheDocument()
    expect(screen.getByText('Suspicious')).toBeInTheDocument()
  })

  it('shows status badges only when showStatus is enabled', () => {
    const { rerender } = render(
      <BookmarkItem
        bookmark={{
          ...bookmark,
          isPinned: true,
          readAt: null,
          archivedAt: null,
        }}
      />,
    )

    expect(screen.queryByText('Pinned')).not.toBeInTheDocument()
    expect(screen.queryByText('Unread')).not.toBeInTheDocument()
    expect(screen.queryByText('Archived')).not.toBeInTheDocument()

    rerender(
      <BookmarkItem
        showStatus
        bookmark={{
          ...bookmark,
          isPinned: true,
          readAt: null,
          archivedAt: null,
        }}
      />,
    )

    expect(screen.getByText('Pinned')).toBeInTheDocument()
    expect(screen.getByText('Unread')).toBeInTheDocument()
    expect(screen.queryByText('Archived')).not.toBeInTheDocument()

    rerender(
      <BookmarkItem
        showStatus
        bookmark={{
          ...bookmark,
          isPinned: false,
          readAt: '2026-01-03T00:00:00Z',
          archivedAt: '2026-01-04T00:00:00Z',
        }}
      />,
    )

    expect(screen.queryByText('Pinned')).not.toBeInTheDocument()
    expect(screen.queryByText('Unread')).not.toBeInTheDocument()
    expect(screen.getByText('Archived')).toBeInTheDocument()
  })
})
