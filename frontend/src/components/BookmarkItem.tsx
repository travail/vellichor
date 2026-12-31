import { useState, type ReactNode } from 'react'
import type { Bookmark } from '../api/bookmarks'
import { Rating } from './Rating'
import { TagList } from './TagList'

const dateFormat = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

/** One bookmark of a list. The memo is shown only when the API returns one. */
export function BookmarkItem({
  bookmark,
  actions,
  showMetaStatus = false,
}: {
  bookmark: Bookmark
  actions?: ReactNode
  showMetaStatus?: boolean
}) {
  const { page, tags, rate, note, customTitle, customDescription, isPublic, createdAt } = bookmark
  const [failedFaviconUrl, setFailedFaviconUrl] = useState<string>()
  const displayTitle = customTitle || page.title || page.url
  const hasTitle = Boolean(customTitle || page.title)
  const displayDescription = customDescription || page.description
  const showFavicon = Boolean(page.faviconUrl) && failedFaviconUrl !== page.faviconUrl

  return (
    <article className="space-y-2 py-4">
      <div>
        <h2 className="flex items-start gap-2 font-medium break-words">
          {showFavicon && (
            <img
              src={page.faviconUrl ?? undefined}
              alt=""
              width={16}
              height={16}
              loading="lazy"
              referrerPolicy="no-referrer"
              onError={() => setFailedFaviconUrl(page.faviconUrl ?? undefined)}
              className="mt-1 h-4 w-4 shrink-0"
            />
          )}
          <a href={page.url} rel="noreferrer" className="hover:underline">
            {/* The title is missing when the backend has not fetched the page yet. */}
            {displayTitle}
          </a>
        </h2>
        {hasTitle && <p className="text-sm break-all text-gray-500">{page.url}</p>}
        {displayDescription && (
          <p className="mt-1 line-clamp-2 text-sm break-words text-gray-600">{displayDescription}</p>
        )}
        {showMetaStatus && page.metaStatus === 'pending' && (
          <p className="mt-1 text-xs text-gray-400">Fetching metadata…</p>
        )}
      </div>
      <TagList tags={tags} />
      {note && <p className="text-sm break-words whitespace-pre-wrap text-gray-700">{note}</p>}
      <div className="flex flex-wrap items-center gap-3 text-xs text-gray-500">
        <Rating rate={rate} />
        <span className="rounded border border-gray-300 px-2 py-0.5">{isPublic ? 'Public' : 'Private'}</span>
        <time dateTime={createdAt}>{dateFormat.format(new Date(createdAt))}</time>
        {actions}
      </div>
    </article>
  )
}
