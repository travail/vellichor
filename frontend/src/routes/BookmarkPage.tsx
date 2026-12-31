import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { deleteBookmark, getBookmark, refreshBookmarkMeta, updateBookmark, type Bookmark } from '../api/bookmarks'
import { ApiError } from '../api/client'
import {
  bookmarkDetailCacheKey,
  deleteCachedResource,
  invalidateBookmarksCache,
  setCachedResource,
} from '../api/resourceCache'
import { useApiResource } from '../api/useApiResource'
import { useIsMounted } from '../auth/useIsMounted'
import { BookmarkFields } from '../components/BookmarkFields'
import { mergeDraftTag, readBookmarkFields, validateBookmarkFields } from '../components/bookmarkForm'
import { ErrorNotice } from '../components/ErrorNotice'
import { PublicHint } from '../components/PublicHint'
import { useToast } from '../components/toast-context'
import { dangerButtonClass, inputClass, primaryButtonClass, secondaryButtonClass } from '../components/ui'

const META_POLL_INTERVAL_MS = 3_000
const META_POLL_MAX_ATTEMPTS = 10

// The list passes its query string in the location state, so that leaving this
// page returns to the page of the list the user came from.
function useListPath(): string {
  const state = useLocation().state as { listSearch?: string } | null
  return `/${state?.listSearch ?? ''}`
}

function EditForm({ bookmark }: { bookmark: Bookmark }) {
  const navigate = useNavigate()
  const listPath = useListPath()
  const { showToast } = useToast()
  const [tags, setTags] = useState<string[]>(() => bookmark.tags.map((tag) => tag.name))
  const [tagDraft, setTagDraft] = useState('')
  const [tagComposing, setTagComposing] = useState(false)
  const [isPublic, setPublic] = useState(bookmark.isPublic)
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState<'save' | 'delete'>()
  // Undefined until first opened, so that Delete takes the focus back only after
  // the confirmation was closed.
  const [confirming, setConfirming] = useState<boolean>()
  const isMounted = useIsMounted()

  async function send<T>(action: 'save' | 'delete', request: () => Promise<T>, onSuccess: (result: T) => void) {
    setError(undefined)
    setPending(action)
    try {
      const result = await request()
      // Always update/invalidate cache and show feedback even if the user left the page mid-request.
      onSuccess(result)
      // A deleted bookmark must not be reachable with the back button.
      if (isMounted()) navigate(listPath, { replace: action === 'delete' })
    } catch (caught) {
      if (!isMounted()) return
      const failure = asApiError(caught)
      setError(failure.status === 404 ? new ApiError(404, 'This bookmark no longer exists.') : failure)
      setPending(undefined)
    }
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const nextTags = tagComposing ? tags : mergeDraftTag(tags, tagDraft)
    const data = new FormData(event.currentTarget)
    const customTitle = String(data.get('customTitle') ?? '').trim() || null
    const customDescription = String(data.get('customDescription') ?? '').trim() || null
    const fields = {
      ...readBookmarkFields(data, nextTags),
      customTitle,
      customDescription,
    }
    const message = validateBookmarkFields(fields)
    if (message) {
      setError(new ApiError(400, message))
      return
    }
    if (nextTags !== tags) {
      setTags(nextTags)
      setTagDraft('')
    }
    void send(
      'save',
      () => updateBookmark(bookmark.id, { url: bookmark.page.url, ...fields }),
      (updated) => {
        invalidateBookmarksCache()
        setCachedResource(bookmarkDetailCacheKey(bookmark.id), updated)
        showToast('Bookmark updated.')
      },
    )
  }

  return (
    <div className="space-y-4">
      {error && <ErrorNotice error={error} />}
      <form noValidate onSubmit={handleSubmit} className="space-y-4">
        <label className="block text-sm">
          Title
          <input
            type="text"
            name="customTitle"
            defaultValue={bookmark.customTitle ?? ''}
            placeholder={bookmark.page.title ?? bookmark.page.url}
            className={inputClass}
          />
          <span className="mt-1 block text-xs text-gray-500">
            Leave blank to use the fetched page title.
          </span>
        </label>
        <label className="block text-sm">
          Description
          <textarea
            name="customDescription"
            rows={3}
            defaultValue={bookmark.customDescription ?? ''}
            placeholder={bookmark.page.description ?? ''}
            className={inputClass}
          />
          <span className="mt-1 block text-xs text-gray-500">
            Leave blank to use the fetched page description.
          </span>
        </label>
        <BookmarkFields
          bookmark={bookmark}
          tags={tags}
          onTagsChange={setTags}
          tagDraft={tagDraft}
          onTagDraftChange={setTagDraft}
          onTagComposingChange={setTagComposing}
          onPublicChange={setPublic}
          publicHint={isPublic && <PublicHint />}
        />
        <div className="flex items-center gap-4">
          <button type="submit" disabled={pending !== undefined} className={primaryButtonClass}>
            {pending === 'save' ? 'Saving…' : 'Save'}
          </button>
          {/* A request already sent cannot be taken back, so do not offer to cancel it. */}
          {pending === undefined && (
            <Link to={listPath} className="text-sm hover:underline">
              Cancel
            </Link>
          )}
        </div>
      </form>

      <div className="border-t border-gray-200 pt-4">
        {confirming ? (
          <div
            role="alertdialog"
            aria-labelledby="delete-question"
            onKeyDown={(event) => {
              if (event.key === 'Escape' && pending === undefined) setConfirming(false)
            }}
            className="space-y-3 rounded border border-red-200 bg-red-50 p-4"
          >
            <p id="delete-question" className="text-sm">
              Delete this bookmark? This cannot be undone.
            </p>
            <div className="flex items-center gap-3">
              <button
                type="button"
                disabled={pending !== undefined}
                onClick={() =>
                  void send(
                    'delete',
                    () => deleteBookmark(bookmark.id),
                    () => {
                      invalidateBookmarksCache()
                      deleteCachedResource(bookmarkDetailCacheKey(bookmark.id))
                      showToast('Bookmark deleted.')
                    },
                  )
                }
                className={dangerButtonClass}
              >
                {pending === 'delete' ? 'Deleting…' : 'Delete bookmark'}
              </button>
              <button
                type="button"
                autoFocus
                disabled={pending !== undefined}
                onClick={() => setConfirming(false)}
                className={`${secondaryButtonClass} bg-white`}
              >
                Keep
              </button>
            </div>
          </div>
        ) : (
          <button
            type="button"
            autoFocus={confirming === false}
            disabled={pending !== undefined}
            onClick={() => setConfirming(true)}
            className={secondaryButtonClass}
          >
            Delete
          </button>
        )}
      </div>
    </div>
  )
}

export function BookmarkPage() {
  const { id = '' } = useParams()
  const listPath = useListPath()
  const { showToast } = useToast()
  const isMounted = useIsMounted()
  const [refreshing, setRefreshing] = useState(false)
  const [refreshError, setRefreshError] = useState<ApiError>()
  const [failedFaviconUrl, setFailedFaviconUrl] = useState<string>()
  const { data, error, loading, reload, silentReload, setData } = useApiResource(
    (signal) => getBookmark(id, signal),
    [id],
    { cacheKey: bookmarkDetailCacheKey(id) },
  )
  // An id that is not a UUID is answered with 400, and names no bookmark either.
  const loadError = error?.status === 400 ? new ApiError(404, 'bookmark not found') : error

  const isPendingMeta = data?.page.metaStatus === 'pending'
  const pollCountRef = useRef(0)

  useEffect(() => {
    pollCountRef.current = 0
  }, [id])

  // Note: silentReload swallows transient errors without changing `data`, so
  // polling intentionally stops after a failed poll until the next manual load.
  useEffect(() => {
    if (!isPendingMeta) {
      pollCountRef.current = 0
      return
    }
    if (pollCountRef.current >= META_POLL_MAX_ATTEMPTS) return
    const timer = window.setTimeout(() => {
      pollCountRef.current += 1
      silentReload()
    }, META_POLL_INTERVAL_MS)
    return () => window.clearTimeout(timer)
  }, [isPendingMeta, data, silentReload])

  async function handleRefreshMeta() {
    if (!data) return
    setRefreshError(undefined)
    setRefreshing(true)
    try {
      const updated = await refreshBookmarkMeta(data.id)
      invalidateBookmarksCache()
      pollCountRef.current = 0
      showToast(
        updated.page.metaStatus === 'pending'
          ? 'Metadata refresh scheduled.'
          : 'Metadata refresh is temporarily skipped due to cooldown.',
      )
      if (isMounted()) {
        setData(updated)
      } else {
        setCachedResource(bookmarkDetailCacheKey(data.id), updated)
      }
    } catch (caught) {
      if (!isMounted()) return
      setRefreshError(asApiError(caught))
    } finally {
      if (isMounted()) setRefreshing(false)
    }
  }

  const displayTitle = data ? data.customTitle || data.page.title || data.page.url : ''
  const displayDescription = data ? data.customDescription || data.page.description : null
  const showFavicon = Boolean(data?.page.faviconUrl) && failedFaviconUrl !== data?.page.faviconUrl

  return (
    <div className="space-y-4">
      <h1 className="text-xl font-semibold">Edit bookmark</h1>
      {/* Retrying cannot bring back a bookmark that is not there. */}
      {loadError && <ErrorNotice error={loadError} onRetry={loadError.status === 404 ? undefined : reload} />}
      {loading && <p className="text-gray-500">Loading…</p>}
      {error && (
        <Link to={listPath} className="text-sm underline">
          Back to bookmarks
        </Link>
      )}
      {data && (
        <>
          <div className="space-y-2">
            <h2 className="flex items-start gap-2 font-medium break-words">
              {showFavicon && (
                <img
                  src={data.page.faviconUrl ?? undefined}
                  alt=""
                  width={16}
                  height={16}
                  loading="lazy"
                  referrerPolicy="no-referrer"
                  onError={() => setFailedFaviconUrl(data.page.faviconUrl ?? undefined)}
                  className="mt-1 h-4 w-4 shrink-0"
                />
              )}
              <span>{displayTitle}</span>
            </h2>
            <a
              href={data.page.url}
              target="_blank"
              rel="noreferrer"
              className="block text-sm break-all text-gray-500 hover:underline"
            >
              {data.page.url}
            </a>
            {displayDescription && <p className="text-sm break-words text-gray-600">{displayDescription}</p>}
            <div className="flex flex-wrap items-center gap-3 text-xs text-gray-500">
              {data.page.metaStatus && (
                <span>
                  Metadata status:{' '}
                  {data.page.metaStatus === 'pending'
                    ? 'Fetching metadata…'
                    : data.page.metaStatus === 'failed'
                      ? 'Failed'
                      : 'Fetched'}
                </span>
              )}
              <button
                type="button"
                disabled={refreshing}
                onClick={() => void handleRefreshMeta()}
                className={secondaryButtonClass}
              >
                {refreshing ? 'Refreshing…' : 'Refresh metadata'}
              </button>
            </div>
            {refreshError && <ErrorNotice error={refreshError} />}
          </div>
          <EditForm key={data.id} bookmark={data} />
        </>
      )}
    </div>
  )
}
