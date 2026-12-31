import { useEffect, useRef } from 'react'
import { Link, useSearchParams } from 'react-router'
import { listBookmarks, type BookmarkFilters } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { BOOKMARKS_LIST_CACHE_PREFIX } from '../api/resourceCache'
import { useApiResource } from '../api/useApiResource'
import { hasFilters, parseFilters, toListSearch, validateFilters } from '../components/bookmarkFilters'
import { BookmarkSearch } from '../components/BookmarkSearch'
import { ErrorNotice } from '../components/ErrorNotice'
import { PAGE_SIZE, parsePage } from '../components/bookmarkPagination'
import { PaginatedBookmarkList } from '../components/PaginatedBookmarkList'

const META_POLL_INTERVAL_MS = 3_000
const META_POLL_MAX_ATTEMPTS = 10

export function BookmarkListPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const page = parsePage(searchParams.get('page'))
  const filters = parseFilters(searchParams)
  const problem = validateFilters(filters)
  const cacheKey = problem
    ? undefined
    : `${BOOKMARKS_LIST_CACHE_PREFIX}${JSON.stringify([page, PAGE_SIZE, filters.q, filters.tag, filters.rate ?? null])}`
  const { data, error, loading, reload, silentReload } = useApiResource(
    (signal) =>
      problem
        ? Promise.reject(new ApiError(400, problem))
        : listBookmarks({ page, limit: PAGE_SIZE, ...filters }, signal),
    [page, filters.q, filters.tag, filters.rate],
    { cacheKey },
  )
  const hasPendingMeta = Boolean(data?.items.some((item) => item.page.metaStatus === 'pending'))
  const pollCountRef = useRef(0)

  // Note: silentReload swallows transient errors without changing `data`, so
  // polling intentionally stops after a failed poll until the next load.
  useEffect(() => {
    if (!hasPendingMeta) {
      pollCountRef.current = 0
      return
    }
    if (pollCountRef.current >= META_POLL_MAX_ATTEMPTS) return
    const timer = window.setTimeout(() => {
      pollCountRef.current += 1
      silentReload()
    }, META_POLL_INTERVAL_MS)
    return () => window.clearTimeout(timer)
  }, [hasPendingMeta, data, silentReload])

  const listPath = (toPage: number) => `/${toListSearch(filters, toPage)}`
  // A changed condition starts again from the first page.
  const changeFilters = (changed: BookmarkFilters, replace?: boolean) =>
    setSearchParams(toListSearch(changed), { replace })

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

      {data && (
        <PaginatedBookmarkList
          data={data}
          page={page}
          pageTo={listPath}
          showMetaStatus
          emptyMessage={hasFilters(filters) ? 'No bookmarks match.' : 'No bookmarks yet.'}
          renderActions={(bookmark) => (
            <Link
              to={`/bookmarks/${bookmark.id}`}
              state={{ listSearch: toListSearch(filters, page) }}
              aria-label={`Edit ${bookmark.customTitle || bookmark.page.title || bookmark.page.url}`}
              className="underline"
            >
              Edit
            </Link>
          )}
        />
      )}
    </div>
  )
}
