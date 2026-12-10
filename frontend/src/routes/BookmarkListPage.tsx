import { Link, useSearchParams } from 'react-router'
import { listBookmarks } from '../api/bookmarks'
import { useApiResource } from '../api/useApiResource'
import { BookmarkItem } from '../components/BookmarkItem'
import { ErrorNotice } from '../components/ErrorNotice'

const PAGE_SIZE = 20

// Anything but a positive integer of a sane size is the first page.
function parsePage(value: string | null): number {
  return value && /^[1-9]\d{0,8}$/.test(value) ? Number(value) : 1
}

const linkClass = 'rounded border border-gray-300 px-3 py-1 hover:bg-gray-50'

export function BookmarkListPage() {
  const [searchParams] = useSearchParams()
  const page = parsePage(searchParams.get('page'))
  const { data, error, loading, reload } = useApiResource(
    (signal) => listBookmarks({ page, limit: PAGE_SIZE }, signal),
    [page],
  )
  const pageCount = data ? Math.max(1, Math.ceil(data.total / PAGE_SIZE)) : 1

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Bookmarks</h1>
        <Link to="/bookmarks/new" className="rounded bg-gray-900 px-3 py-1 text-sm text-white hover:bg-gray-700">
          Add bookmark
        </Link>
      </div>

      {error && <ErrorNotice error={error} onRetry={reload} />}
      {loading && <p className="text-gray-500">Loading…</p>}

      {data && data.total === 0 && <p className="text-gray-500">No bookmarks yet.</p>}
      {data && data.total > 0 && data.items.length === 0 && (
        <p className="text-gray-500">
          There is nothing on this page.{' '}
          <Link to="/" className="underline">
            Go to the first page
          </Link>
        </p>
      )}
      {data && data.items.length > 0 && (
        <ul className="divide-y divide-gray-200">
          {data.items.map((bookmark) => (
            <li key={bookmark.id}>
              <BookmarkItem
                bookmark={bookmark}
                actions={
                  <Link
                    to={`/bookmarks/${bookmark.id}`}
                    state={{ listSearch: page > 1 ? `?page=${page}` : '' }}
                    aria-label={`Edit ${bookmark.page.title || bookmark.page.url}`}
                    className="underline"
                  >
                    Edit
                  </Link>
                }
              />
            </li>
          ))}
        </ul>
      )}

      {data && data.items.length > 0 && pageCount > 1 && (
        <nav aria-label="Pagination" className="flex items-center justify-between text-sm">
          <span>
            {page > 1 && (
              <Link to={page === 2 ? '/' : `/?page=${page - 1}`} className={linkClass}>
                Previous
              </Link>
            )}
          </span>
          <span className="text-gray-500">
            Page {page} of {pageCount}
          </span>
          <span>
            {page < pageCount && (
              <Link to={`/?page=${page + 1}`} className={linkClass}>
                Next
              </Link>
            )}
          </span>
        </nav>
      )}
    </div>
  )
}
