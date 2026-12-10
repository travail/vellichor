import { Link, useParams, useSearchParams } from 'react-router'
import { useApiResource } from '../api/useApiResource'
import { listPublicBookmarks } from '../api/publicBookmarks'
import { BookmarkItem } from '../components/BookmarkItem'
import { ErrorNotice } from '../components/ErrorNotice'
import { NotFoundPage } from './NotFoundPage'

const PAGE_SIZE = 20

// Anything but a positive integer of a sane size is the first page.
function parsePage(value: string | null): number {
  return value && /^[1-9]\d{0,8}$/.test(value) ? Number(value) : 1
}

const linkClass = 'rounded border border-gray-300 px-3 py-1 hover:bg-gray-50'

function PublicBookmarks({ username }: { username: string }) {
  const [searchParams] = useSearchParams()
  const page = parsePage(searchParams.get('page'))
  const { data, error, loading, reload } = useApiResource(
    (signal) => listPublicBookmarks(username, { page, limit: PAGE_SIZE }, signal),
    [username, page],
  )
  const pageCount = data ? Math.max(1, Math.ceil(data.total / PAGE_SIZE)) : 1
  const pageTo = (n: number) => ({ search: n === 1 ? '' : `?page=${n}` })

  if (error?.status === 404) {
    return (
      <div className="space-y-2">
        <h1 className="text-xl font-semibold">User not found</h1>
        <p className="break-all text-gray-500">There is no user named @{username}.</p>
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <h1 className="text-xl font-semibold break-all">Public bookmarks of @{username}</h1>

      {error && <ErrorNotice error={error} onRetry={reload} />}
      {loading && <p className="text-gray-500">Loading…</p>}

      {data && data.total === 0 && <p className="text-gray-500">No public bookmarks yet.</p>}
      {data && data.total > 0 && data.items.length === 0 && (
        <p className="text-gray-500">
          There is nothing on this page.{' '}
          <Link to={pageTo(1)} className="underline">
            Go to the first page
          </Link>
        </p>
      )}
      {data && data.items.length > 0 && (
        <ul className="divide-y divide-gray-200">
          {data.items.map((bookmark) => (
            <li key={bookmark.id}>
              <BookmarkItem bookmark={bookmark} />
            </li>
          ))}
        </ul>
      )}

      {data && data.items.length > 0 && pageCount > 1 && (
        <nav aria-label="Pagination" className="flex items-center justify-between text-sm">
          <span>
            {page > 1 && (
              <Link to={pageTo(page - 1)} className={linkClass}>
                Previous
              </Link>
            )}
          </span>
          <span className="text-gray-500">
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
    </div>
  )
}

/**
 * The page at /@{username}. A dynamic segment of react-router cannot start
 * with a literal "@", so the route takes any single segment and this checks it.
 */
export function UserBookmarksPage() {
  const { handle = '' } = useParams()
  if (!handle.startsWith('@') || handle.length === 1) return <NotFoundPage />
  return <PublicBookmarks username={handle.slice(1)} />
}
