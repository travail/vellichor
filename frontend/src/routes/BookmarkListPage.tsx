import { Link, useSearchParams } from 'react-router'
import { listBookmarks, type BookmarkFilters } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { useApiResource } from '../api/useApiResource'
import { hasFilters, parseFilters, toListSearch, validateFilters } from '../components/bookmarkFilters'
import { BookmarkItem } from '../components/BookmarkItem'
import { BookmarkSearch } from '../components/BookmarkSearch'
import { ErrorNotice } from '../components/ErrorNotice'

const PAGE_SIZE = 20

// Anything but a positive integer of a sane size is the first page.
function parsePage(value: string | null): number {
  return value && /^[1-9]\d{0,8}$/.test(value) ? Number(value) : 1
}

const linkClass = 'rounded border border-gray-300 px-3 py-1 hover:bg-gray-50'

export function BookmarkListPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const page = parsePage(searchParams.get('page'))
  const filters = parseFilters(searchParams)
  const problem = validateFilters(filters)
  const { data, error, loading, reload } = useApiResource(
    (signal) =>
      problem
        ? Promise.reject(new ApiError(400, problem))
        : listBookmarks({ page, limit: PAGE_SIZE, ...filters }, signal),
    [page, filters.q, filters.tag, filters.rate],
  )
  const listPath = (toPage: number) => `/${toListSearch(filters, toPage)}`
  // A changed condition starts again from the first page.
  const changeFilters = (changed: BookmarkFilters, replace?: boolean) =>
    setSearchParams(toListSearch(changed), { replace })
  const pageCount = data ? Math.max(1, Math.ceil(data.total / PAGE_SIZE)) : 1

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Bookmarks</h1>
        <Link to="/bookmarks/new" className="rounded bg-gray-900 px-3 py-1 text-sm text-white hover:bg-gray-700">
          Add bookmark
        </Link>
      </div>

      <BookmarkSearch filters={filters} onChange={changeFilters} />

      {/* Retrying cannot make rejected conditions valid. */}
      {error && <ErrorNotice error={error} onRetry={problem ? undefined : reload} />}
      {loading && <p className="text-gray-500">Loading…</p>}

      {data && data.total === 0 && (
        <p className="text-gray-500">{hasFilters(filters) ? 'No bookmarks match.' : 'No bookmarks yet.'}</p>
      )}
      {data && data.total > 0 && data.items.length === 0 && (
        <p className="text-gray-500">
          There is nothing on this page.{' '}
          <Link to={listPath(1)} className="underline">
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
                    state={{ listSearch: toListSearch(filters, page) }}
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
              <Link to={listPath(page - 1)} className={linkClass}>
                Previous
              </Link>
            )}
          </span>
          <span className="text-gray-500">
            Page {page} of {pageCount}
          </span>
          <span>
            {page < pageCount && (
              <Link to={listPath(page + 1)} className={linkClass}>
                Next
              </Link>
            )}
          </span>
        </nav>
      )}
    </div>
  )
}
