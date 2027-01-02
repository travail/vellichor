import { type ReactNode } from 'react'
import type { Bookmark } from '../api/bookmarks'
import { getBookmarkDisplay } from './bookmarkDisplay'
import { BookmarkFavicon } from './BookmarkFavicon'
import { Rating } from './Rating'
import { TagList } from './TagList'
import { isWebURL } from './url'

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** One bookmark of a list. The memo is shown only when the API returns one. */
export function BookmarkItem({
  bookmark,
  actions,
  showMetaStatus = false,
  showStatus = false,
  onTagClick,
}: {
  bookmark: Bookmark
  actions?: ReactNode
  showMetaStatus?: boolean
  showStatus?: boolean
  onTagClick?: (tagName: string) => void
}) {
  const { page, tags, rate, note, isPublic, readAt, archivedAt, isPinned, createdAt } = bookmark
  const { displayTitle, hasTitle, displayDescription } = getBookmarkDisplay(bookmark)
  const isUnread = readAt == null
  const isArchived = archivedAt != null

  return (
    <article className="space-y-2 py-4">
      <div>
        <h2 className="flex items-start gap-2 font-medium break-words">
          <BookmarkFavicon url={page.faviconUrl} />
          {isWebURL(page.url) ? (
            <a href={page.url} target="_blank" rel="noopener noreferrer" className="hover:underline">
              {/* The title is missing when the backend has not fetched the page yet. */}
              {displayTitle}
            </a>
          ) : (
            <span>{displayTitle}</span>
          )}
        </h2>
        {hasTitle && <p className="text-sm break-all text-ink-muted">{page.url}</p>}
        {displayDescription && (
          <p className="mt-1 line-clamp-2 text-sm break-words text-ink-secondary">{displayDescription}</p>
        )}
        {showMetaStatus && page.metaStatus === 'pending' && (
          <p className="mt-1 text-xs text-ink-muted">Fetching metadata…</p>
        )}
      </div>
      <TagList tags={tags} onTagClick={onTagClick} />
      {note && <p className="text-sm break-words whitespace-pre-wrap text-ink-secondary">{note}</p>}
      <div className="flex flex-wrap items-center gap-3 text-xs text-ink-muted">
        <Rating rate={rate} />
        <span className="rounded border border-line-strong px-2 py-0.5">{isPublic ? 'Public' : 'Private'}</span>
        {showStatus && isPinned && (
          <span className="rounded border border-accent bg-surface-subtle px-2 py-0.5 font-medium text-ink">
            Pinned
          </span>
        )}
        {showStatus && isArchived && (
          <span className="rounded border border-line-strong px-2 py-0.5">Archived</span>
        )}
        {showStatus && !isArchived && isUnread && (
          <span className="rounded border border-line-strong px-2 py-0.5">Unread</span>
        )}
        <time dateTime={createdAt}>{dateFormat.format(new Date(createdAt))}</time>
        {actions}
      </div>
    </article>
  )
}
