import { useQuery } from '@tanstack/react-query'
import { useParams, useSearchParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { listPublicBookmarks } from '../api/publicBookmarks'
import { publicBookmarkKeys } from '../api/queryKeys'
import { ErrorNotice } from '../components/ErrorNotice'
import { PAGE_SIZE, parsePage } from '../components/bookmarkPagination'
import { PaginatedBookmarkList } from '../components/PaginatedBookmarkList'
import { BookmarkListSkeleton } from '../components/Skeleton'
import { useDocumentTitle } from '../components/useDocumentTitle'
import { NotFoundPage } from './NotFoundPage'

function PublicBookmarks({ username }: { username: string }) {
  const [searchParams] = useSearchParams()
  const page = parsePage(searchParams.get('page'))
  const { data, error, isLoading, refetch } = useQuery({
    queryKey: publicBookmarkKeys.list(username, page, PAGE_SIZE),
    queryFn: ({ signal }) => listPublicBookmarks(username, { page, limit: PAGE_SIZE }, signal),
  })
  const apiError = error ? asApiError(error) : undefined
  const pageTo = (n: number) => ({ search: n === 1 ? '' : `?page=${n}` })
  useDocumentTitle(apiError?.status === 404 ? 'User not found' : `@${username}`)

  if (apiError?.status === 404) {
    return (
      <div className="space-y-2">
        <h1 className="text-xl font-semibold">User not found</h1>
        <p className="break-all text-ink-muted">There is no user named @{username}.</p>
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <h1 className="text-xl font-semibold break-all">Public bookmarks of @{username}</h1>

      {apiError && <ErrorNotice error={apiError} onRetry={() => void refetch()} />}
      {isLoading && <BookmarkListSkeleton />}

      {data && (
        <PaginatedBookmarkList
          data={data}
          page={page}
          pageTo={pageTo}
          emptyMessage="No public bookmarks yet."
        />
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
