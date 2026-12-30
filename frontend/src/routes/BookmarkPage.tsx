import { useState, type FormEvent } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { deleteBookmark, getBookmark, updateBookmark, type Bookmark } from '../api/bookmarks'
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
import { dangerButtonClass, primaryButtonClass, secondaryButtonClass } from '../components/ui'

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
    const fields = readBookmarkFields(data, nextTags)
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
  const { data, error, loading, reload } = useApiResource(
    (signal) => getBookmark(id, signal),
    [id],
    { cacheKey: bookmarkDetailCacheKey(id) },
  )
  // An id that is not a UUID is answered with 400, and names no bookmark either.
  const loadError = error?.status === 400 ? new ApiError(404, 'bookmark not found') : error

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
          {/* The title and the URL come from the page and cannot be edited. */}
          <div>
            <h2 className="font-medium break-words">{data.page.title || data.page.url}</h2>
            <a
              href={data.page.url}
              target="_blank"
              rel="noreferrer"
              className="text-sm break-all text-gray-500 hover:underline"
            >
              {data.page.url}
            </a>
          </div>
          <EditForm key={data.id} bookmark={data} />
        </>
      )}
    </div>
  )
}
