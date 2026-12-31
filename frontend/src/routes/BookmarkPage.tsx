import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import {
  deleteBookmark,
  getBookmark,
  refreshBookmarkMeta,
  updateBookmark,
  type Bookmark,
  type BookmarkInput,
} from '../api/bookmarks'
import { ApiError } from '../api/client'
import { bookmarkKeys, invalidateBookmarksQueries } from '../api/queryKeys'
import { useIsMounted } from '../auth/useIsMounted'
import { getBookmarkDisplay } from '../components/bookmarkDisplay'
import { BookmarkFavicon } from '../components/BookmarkFavicon'
import { BookmarkFields } from '../components/BookmarkFields'
import {
  mergeDraftTag,
  readBookmarkFields,
  validateBookmarkFieldErrors,
  type BookmarkFieldErrors,
} from '../components/bookmarkForm'
import { ErrorNotice } from '../components/ErrorNotice'
import { PublicHint } from '../components/PublicHint'
import { BookmarkDetailSkeleton } from '../components/Skeleton'
import { useToast } from '../components/toast-context'
import { dangerButtonClass, inputClass, primaryButtonClass, secondaryButtonClass } from '../components/ui'
import { isWebURL } from '../components/url'
import { useDocumentTitle } from '../components/useDocumentTitle'
import { useMetaRefetchInterval } from '../components/useMetaRefetchInterval'
import { useUnsavedChangesWarning } from '../components/useUnsavedChangesWarning'

// The list passes its query string in the location state, so that leaving this
// page returns to the page of the list the user came from.
function useListPath(): string {
  const state = useLocation().state as { listSearch?: string } | null
  return `/${state?.listSearch ?? ''}`
}

function toActionError(caught: unknown): ApiError {
  const failure = asApiError(caught)
  return failure.status === 404 ? new ApiError(404, 'This bookmark no longer exists.') : failure
}

function EditForm({ bookmark }: { bookmark: Bookmark }) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const listPath = useListPath()
  const { showToast } = useToast()
  const customTitleErrorId = useId()
  const customDescriptionErrorId = useId()
  const [tags, setTags] = useState<string[]>(() => bookmark.tags.map((tag) => tag.name))
  const [tagDraft, setTagDraft] = useState('')
  const [tagComposing, setTagComposing] = useState(false)
  const [isPublic, setPublic] = useState(bookmark.isPublic)
  const [fieldErrors, setFieldErrors] = useState<BookmarkFieldErrors>({})
  const [isDirty, setIsDirty] = useState(false)
  // Undefined until first opened, so that Delete takes the focus back only after
  // the confirmation was closed.
  const [confirming, setConfirming] = useState<boolean>()
  const dialogRef = useRef<HTMLDivElement>(null)
  const keepButtonRef = useRef<HTMLButtonElement>(null)
  const deleteTriggerRef = useRef<HTMLButtonElement>(null)
  const isMounted = useIsMounted()

  // Hook-level callbacks run even if the user leaves the page mid-request.
  const saveMutation = useMutation({
    mutationFn: (payload: BookmarkInput) => updateBookmark(bookmark.id, payload),
    onSuccess: (updated) => {
      allowNavigation()
      setIsDirty(false)
      void invalidateBookmarksQueries(queryClient)
      queryClient.setQueryData(bookmarkKeys.detail(bookmark.id), updated)
      showToast('Bookmark updated.')
      if (isMounted()) void navigate(listPath)
    },
  })

  const deleteMutation = useMutation({
    mutationFn: () => deleteBookmark(bookmark.id),
    onSuccess: () => {
      allowNavigation()
      setIsDirty(false)
      void invalidateBookmarksQueries(queryClient)
      queryClient.removeQueries({ queryKey: bookmarkKeys.detail(bookmark.id) })
      showToast('Bookmark deleted.')
      // A deleted bookmark must not be reachable with the back button.
      if (isMounted()) void navigate(listPath, { replace: true })
    },
  })

  const pending: 'save' | 'delete' | undefined = saveMutation.isPending
    ? 'save'
    : deleteMutation.isPending
      ? 'delete'
      : undefined
  const { allowNavigation } = useUnsavedChangesWarning(isDirty && pending === undefined)

  useEffect(() => {
    if (confirming === true) {
      keepButtonRef.current?.focus()
    } else if (confirming === false) {
      deleteTriggerRef.current?.focus()
    }
  }, [confirming])

  useEffect(() => {
    if (!confirming) return
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && pending === undefined) {
        event.preventDefault()
        setConfirming(false)
        return
      }
      if (event.key !== 'Tab') return
      const dialog = dialogRef.current
      if (!dialog) return
      const focusable = Array.from(
        dialog.querySelectorAll<HTMLElement>(
          'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
        ),
      )
      if (focusable.length === 0) {
        event.preventDefault()
        return
      }
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      const active = document.activeElement
      if (event.shiftKey) {
        if (active === first || !dialog.contains(active)) {
          event.preventDefault()
          last.focus()
        }
      } else if (active === last || !dialog.contains(active)) {
        event.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [confirming, pending])

  const apiError = saveMutation.error
    ? toActionError(saveMutation.error)
    : deleteMutation.error
      ? toActionError(deleteMutation.error)
      : undefined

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
    const errors = validateBookmarkFieldErrors(fields)
    if (Object.keys(errors).length > 0) {
      saveMutation.reset()
      deleteMutation.reset()
      setFieldErrors(errors)
      return
    }
    if (nextTags !== tags) {
      setTags(nextTags)
      setTagDraft('')
    }
    setFieldErrors({})
    deleteMutation.reset()
    saveMutation.mutate({ url: bookmark.page.url, ...fields })
  }

  function handleDelete() {
    setFieldErrors({})
    saveMutation.reset()
    deleteMutation.mutate()
  }

  return (
    <div className="space-y-4">
      {apiError && <ErrorNotice error={apiError} />}
      <form
        noValidate
        onSubmit={handleSubmit}
        onChange={() => setIsDirty(true)}
        onInput={() => setIsDirty(true)}
        className="space-y-4"
      >
        <div>
          <label className="block text-sm">
            Title
            <input
              type="text"
              name="customTitle"
              defaultValue={bookmark.customTitle ?? ''}
              placeholder={bookmark.page.title ?? bookmark.page.url}
              aria-invalid={fieldErrors.customTitle !== undefined}
              aria-describedby={fieldErrors.customTitle ? customTitleErrorId : undefined}
              className={inputClass}
            />
            <span className="mt-1 block text-xs text-ink-muted">
              Leave blank to use the fetched page title.
            </span>
          </label>
          {fieldErrors.customTitle && (
            <p id={customTitleErrorId} role="alert" className="mt-1 text-xs text-danger-text">
              {fieldErrors.customTitle}
            </p>
          )}
        </div>
        <div>
          <label className="block text-sm">
            Description
            <textarea
              name="customDescription"
              rows={3}
              defaultValue={bookmark.customDescription ?? ''}
              placeholder={bookmark.page.description ?? ''}
              aria-invalid={fieldErrors.customDescription !== undefined}
              aria-describedby={fieldErrors.customDescription ? customDescriptionErrorId : undefined}
              className={inputClass}
            />
            <span className="mt-1 block text-xs text-ink-muted">
              Leave blank to use the fetched page description.
            </span>
          </label>
          {fieldErrors.customDescription && (
            <p id={customDescriptionErrorId} role="alert" className="mt-1 text-xs text-danger-text">
              {fieldErrors.customDescription}
            </p>
          )}
        </div>
        <BookmarkFields
          bookmark={bookmark}
          tags={tags}
          onTagsChange={(next) => {
            setIsDirty(true)
            setTags(next)
          }}
          tagDraft={tagDraft}
          onTagDraftChange={(next) => {
            if (next !== tagDraft) setIsDirty(true)
            setTagDraft(next)
          }}
          onTagComposingChange={setTagComposing}
          tagsError={fieldErrors.tags}
          noteError={fieldErrors.note}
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

      <div className="border-t border-line pt-4">
        {confirming ? (
          <div
            ref={dialogRef}
            role="alertdialog"
            aria-modal="true"
            aria-labelledby="delete-question"
            className="space-y-3 rounded border border-danger-line bg-danger-surface p-4"
          >
            <p id="delete-question" className="text-sm text-danger-text">
              Delete this bookmark? This cannot be undone.
            </p>
            <div className="flex items-center gap-3">
              <button
                type="button"
                disabled={pending !== undefined}
                onClick={handleDelete}
                className={dangerButtonClass}
              >
                {pending === 'delete' ? 'Deleting…' : 'Delete bookmark'}
              </button>
              <button
                ref={keepButtonRef}
                type="button"
                disabled={pending !== undefined}
                onClick={() => setConfirming(false)}
                className={secondaryButtonClass}
              >
                Keep
              </button>
            </div>
          </div>
        ) : (
          <button
            ref={deleteTriggerRef}
            type="button"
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
  const queryClient = useQueryClient()
  const listPath = useListPath()
  const { showToast } = useToast()
  const [manualFailedId, setManualFailedId] = useState<string>()

  const { refetchInterval, reset: resetMetaPolling } = useMetaRefetchInterval<Bookmark>({
    isPending: (data) => data?.page.metaStatus === 'pending',
    resetKey: id,
  })

  const query = useQuery({
    queryKey: bookmarkKeys.detail(id),
    queryFn: ({ signal }) => getBookmark(id, signal),
    refetchInterval,
  })

  const refreshMutation = useMutation({
    mutationFn: (bookmarkId: string) => refreshBookmarkMeta(bookmarkId),
    onSuccess: (updated, bookmarkId) => {
      void invalidateBookmarksQueries(queryClient)
      // Reset polling baseline before setQueryData advances dataUpdateCount.
      resetMetaPolling()
      queryClient.setQueryData(bookmarkKeys.detail(bookmarkId), updated)
      showToast(
        updated.page.metaStatus === 'pending'
          ? 'Metadata refresh scheduled.'
          : 'Metadata refresh is temporarily skipped due to cooldown.',
      )
    },
  })

  const handleRetry = () => {
    const targetId = id
    void query.refetch().then((result) => {
      setManualFailedId(result.isError ? targetId : undefined)
    })
  }

  // Background refetch failures keep existing data without showing an error banner.
  const showQueryError = query.isError && (query.data === undefined || manualFailedId === id)
  const rawError = showQueryError && query.error ? asApiError(query.error) : undefined
  // An id that is not a UUID is answered with 400, and names no bookmark either.
  const loadError = rawError?.status === 400 ? new ApiError(404, 'bookmark not found') : rawError
  const refreshError = refreshMutation.error ? asApiError(refreshMutation.error) : undefined

  const data = query.data
  const display = data ? getBookmarkDisplay(data) : null
  useDocumentTitle(display ? display.displayTitle : 'Edit bookmark')

  return (
    <div className="space-y-4">
      <h1 className="text-xl font-semibold">Edit bookmark</h1>
      {/* Retrying cannot bring back a bookmark that is not there. */}
      {loadError && <ErrorNotice error={loadError} onRetry={loadError.status === 404 ? undefined : handleRetry} />}
      {query.isLoading && <BookmarkDetailSkeleton />}
      {loadError && (
        <Link to={listPath} className="text-sm underline">
          Back to bookmarks
        </Link>
      )}
      {data && display && (
        <>
          <div className="space-y-2">
            <h2 className="flex items-start gap-2 font-medium break-words">
              <BookmarkFavicon url={data.page.faviconUrl} />
              <span>{display.displayTitle}</span>
            </h2>
            {isWebURL(data.page.url) ? (
              <a
                href={data.page.url}
                target="_blank"
                rel="noopener noreferrer"
                className="block text-sm break-all text-ink-muted hover:underline"
              >
                {data.page.url}
              </a>
            ) : (
              <p className="block text-sm break-all text-ink-muted">{data.page.url}</p>
            )}
            {display.displayDescription && (
              <p className="text-sm break-words text-ink-secondary">{display.displayDescription}</p>
            )}
            <div className="flex flex-wrap items-center gap-3 text-xs text-ink-muted">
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
                disabled={refreshMutation.isPending}
                onClick={() => refreshMutation.mutate(data.id)}
                className={secondaryButtonClass}
              >
                {refreshMutation.isPending ? 'Refreshing…' : 'Refresh metadata'}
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
