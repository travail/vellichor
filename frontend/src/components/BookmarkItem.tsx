import type { ReactNode } from 'react'
import type { Bookmark } from '../api/bookmarks'
import { Rating } from './Rating'
import { TagList } from './TagList'

const dateFormat = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

/** One bookmark of a list. The memo is shown only when the API returns one. */
export function BookmarkItem({ bookmark, actions }: { bookmark: Bookmark; actions?: ReactNode }) {
  const { page, tags, rate, note, isPublic, createdAt } = bookmark

  return (
    <article className="space-y-2 py-4">
      <div>
        <h2 className="font-medium break-words">
          <a href={page.url} rel="noreferrer" className="hover:underline">
            {/* The title is missing when the backend could not fetch the page. */}
            {page.title || page.url}
          </a>
        </h2>
        {page.title && <p className="text-sm break-all text-gray-500">{page.url}</p>}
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
