import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { listBookmarks, type BookmarkFilters, type BookmarkList } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { bookmarkKeys } from '../api/queryKeys'
import { hasFilters, parseFilters, toListSearch, validateFilters } from '../components/bookmarkFilters'
import { BookmarkSearch } from '../components/BookmarkSearch'
import { ErrorNotice } from '../components/ErrorNotice'
import { PAGE_SIZE, parsePage } from '../components/bookmarkPagination'
import { PaginatedBookmarkList } from '../components/PaginatedBookmarkList'
import { BookmarkListSkeleton } from '../components/Skeleton'
import { useMetaRefetchInterval } from '../components/useMetaRefetchInterval'

export function BookmarkListPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const page = parsePage(searchParams.get('page'))
  const filters = parseFilters(searchParams)
  const problem = validateFilters(filters)
  const queryKey = bookmarkKeys.list({ page, limit: PAGE_SIZE, ...filters })
  const resetKey = problem ? '' : JSON.stringify(queryKey)
  const [manualFailedKey, setManualFailedKey] = useState<string>()

  const { refetchInterval } = useMetaRefetchInterval<BookmarkList>({
    isPending: (data) => Boolean(data?.items.some((item) => item.page.metaStatus === 'pending')),
    resetKey,
  })

  const query = useQuery({
    queryKey,
    queryFn: ({ signal }) => listBookmarks({ page, limit: PAGE_SIZE, ...filters }, signal),
    enabled: !problem,
    refetchInterval,
  })

  const handleRetry = () => {
    const key = resetKey
    void query.refetch().then((result) => {
      setManualFailedKey(result.isError ? key : undefined)
    })
  }

  // Background refetch failures (polling, focus, reconnect) keep existing data
  // without showing an error banner; only initial or manual retry failures surface.
  const showQueryError = query.isError && (query.data === undefined || manualFailedKey === resetKey)
  const displayError = problem
    ? new ApiError(400, problem)
    : showQueryError && query.error
      ? asApiError(query.error)
      : undefined

  const listPath = (toPage: number) => `/${toListSearch(filters, toPage)}`
  // A changed condition starts again from the first page.
  const changeFilters = (changed: BookmarkFilters, replace?: boolean) =>
    setSearchParams(toListSearch(changed), { replace })

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Bookmarks</h1>
        <Link
          to="/bookmarks/new"
          className="rounded bg-accent px-3 py-1 text-sm text-accent-ink hover:bg-accent-hover"
        >
          Add bookmark
        </Link>
      </div>

      <BookmarkSearch filters={filters} onChange={changeFilters} />

      {/* Retrying cannot make rejected conditions valid. */}
      {displayError && <ErrorNotice error={displayError} onRetry={problem ? undefined : handleRetry} />}
      {!problem && query.isLoading && <BookmarkListSkeleton />}

      {!problem && query.data && (
        <PaginatedBookmarkList
          data={query.data}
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
