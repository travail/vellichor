import type { ReactNode } from 'react'
import { Link, type To } from 'react-router'
import type { Bookmark, BookmarkList } from '../api/bookmarks'
import { BookmarkItem } from './BookmarkItem'
import { PAGE_SIZE } from './bookmarkPagination'

const linkClass = 'rounded border border-line-strong bg-surface px-3 py-1 text-ink hover:bg-surface-subtle'

interface PaginatedBookmarkListProps {
  data: BookmarkList
  page: number
  pageTo: (page: number) => To
  emptyMessage: string
  showMetaStatus?: boolean
  showStatus?: boolean
  renderActions?: (bookmark: Bookmark) => ReactNode
  onTagClick?: (tagName: string) => void
  selection?: {
    selectedIds: ReadonlySet<string>
    onToggle: (id: string) => void
  }
}

/** A page of bookmarks with its empty states and pagination links. */
export function PaginatedBookmarkList({
  data,
  page,
  pageTo,
  emptyMessage,
  showMetaStatus = false,
  showStatus = false,
  renderActions,
  onTagClick,
  selection,
}: PaginatedBookmarkListProps) {
  const pageCount = Math.max(1, Math.ceil(data.total / PAGE_SIZE))

  return (
    <>
      {data.total === 0 && <p className="text-ink-muted">{emptyMessage}</p>}
      {data.total > 0 && (
        <p className="text-sm text-ink-muted">
          {data.total} {data.total === 1 ? 'bookmark' : 'bookmarks'}
        </p>
      )}
      {data.total > 0 && data.items.length === 0 && (
        <p className="text-ink-muted">
          There is nothing on this page.{' '}
          <Link to={pageTo(1)} className="underline">
            Go to the first page
          </Link>
        </p>
      )}
      {data.items.length > 0 && (
        <ul className="divide-y divide-line">
          {data.items.map((bookmark) => (
            <li key={bookmark.id} className={selection ? 'flex items-start gap-3' : undefined}>
              {selection && (
                <input
                  type="checkbox"
                  checked={selection.selectedIds.has(bookmark.id)}
                  onChange={() => selection.onToggle(bookmark.id)}
                  aria-label={`Select ${bookmark.customTitle || bookmark.page.title || bookmark.page.url}`}
                  className="mt-5 h-4 w-4 shrink-0 rounded border-line-strong"
                />
              )}
              <div className={selection ? 'min-w-0 flex-1' : undefined}>
                <BookmarkItem
                  bookmark={bookmark}
                  showMetaStatus={showMetaStatus}
                  showStatus={showStatus}
                  onTagClick={onTagClick}
                  actions={renderActions?.(bookmark)}
                />
              </div>
            </li>
          ))}
        </ul>
      )}

      {data.items.length > 0 && pageCount > 1 && (
        <nav aria-label="Pagination" className="flex items-center justify-between text-sm">
          <span>
            {page > 1 && (
              <Link to={pageTo(page - 1)} className={linkClass}>
                Previous
              </Link>
            )}
          </span>
          <span className="text-ink-muted">
            Page {page} of {pageCount}
          </span>
          <span>
            {page < pageCount && (
              <Link to={pageTo(page + 1)} className={linkClass}>
                Next
              </Link>
            )}
          </span>
        </nav>
      )}
    </>
  )
}
