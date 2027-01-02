import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import {
  bulkDeleteBookmarks,
  bulkUpdateBookmarkTags,
  bulkUpdateBookmarkVisibility,
  listBookmarks,
  updateBookmarkStatus,
  type BookmarkFilters,
  type BookmarkList,
  type BookmarkStatusInput,
} from '../api/bookmarks'
import { ApiError } from '../api/client'
import { bookmarkKeys, invalidateBookmarksQueries } from '../api/queryKeys'
import {
  hasFilters,
  parseFilters,
  parseTab,
  tabToApiFilters,
  toListSearch,
  validateFilters,
  type BookmarkTab,
} from '../components/bookmarkFilters'
import { MAX_TAGS_PER_BOOKMARK, mergeDraftTag, validateTagName } from '../components/bookmarkForm'
import { BookmarkSearch } from '../components/BookmarkSearch'
import { ErrorNotice } from '../components/ErrorNotice'
import { PAGE_SIZE, parsePage } from '../components/bookmarkPagination'
import { PaginatedBookmarkList } from '../components/PaginatedBookmarkList'
import { BookmarkListSkeleton } from '../components/Skeleton'
import { TagInput } from '../components/TagInput'
import { useToast } from '../components/toast-context'
import { useMetaRefetchInterval } from '../components/useMetaRefetchInterval'

export function BookmarkListPage() {
  const queryClient = useQueryClient()
  const { showToast } = useToast()
  const [searchParams, setSearchParams] = useSearchParams()
  const page = parsePage(searchParams.get('page'))
  const tab = parseTab(searchParams)
  const apiStatusFilters = tabToApiFilters(tab)
  const filters = parseFilters(searchParams)
  const problem = validateFilters(filters)
  const queryKey = bookmarkKeys.list({ page, limit: PAGE_SIZE, ...filters, tab })
  const resetKey = problem ? '' : JSON.stringify(queryKey)
  const [manualFailedKey, setManualFailedKey] = useState<string>()

  const [selecting, setSelecting] = useState(false)
  const [selectionScope, setSelectionScope] = useState(resetKey)
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set())
  const [addTags, setAddTags] = useState<string[]>([])
  const [addDraft, setAddDraft] = useState('')
  const [removeTags, setRemoveTags] = useState<string[]>([])
  const [removeDraft, setRemoveDraft] = useState('')
  const [confirmingDelete, setConfirmingDelete] = useState(false)
  const [bulkError, setBulkError] = useState<ApiError>()

  if (selectionScope !== resetKey) {
    setSelectionScope(resetKey)
    setSelectedIds(new Set())
    setConfirmingDelete(false)
    setBulkError(undefined)
  }

  const { refetchInterval } = useMetaRefetchInterval<BookmarkList>({
    isPending: (data) => Boolean(data?.items.some((item) => item.page.metaStatus === 'pending')),
    resetKey,
  })

  const query = useQuery({
    queryKey,
    queryFn: ({ signal }) => listBookmarks({ page, limit: PAGE_SIZE, ...filters, ...apiStatusFilters }, signal),
    enabled: !problem,
    refetchInterval,
  })

  const refreshCaches = async () => {
    await Promise.all([
      invalidateBookmarksQueries(queryClient),
      queryClient.invalidateQueries({ queryKey: bookmarkKeys.all }),
    ])
  }

  const clearSelection = () => {
    setSelectedIds(new Set())
    setConfirmingDelete(false)
  }

  const bulkTagsMutation = useMutation({
    mutationFn: bulkUpdateBookmarkTags,
    onSuccess: async (res) => {
      setBulkError(undefined)
      setAddTags([])
      setAddDraft('')
      setRemoveTags([])
      setRemoveDraft('')
      clearSelection()
      await refreshCaches()
      showToast(`Updated tags on ${res.affected} ${res.affected === 1 ? 'bookmark' : 'bookmarks'}.`)
    },
    onError: (err) => setBulkError(asApiError(err)),
  })

  const bulkVisibilityMutation = useMutation({
    mutationFn: bulkUpdateBookmarkVisibility,
    onSuccess: async (res, vars) => {
      setBulkError(undefined)
      clearSelection()
      await refreshCaches()
      const label = vars.isPublic ? 'public' : 'private'
      showToast(`Marked ${res.affected} ${res.affected === 1 ? 'bookmark' : 'bookmarks'} as ${label}.`)
    },
    onError: (err) => setBulkError(asApiError(err)),
  })

  const bulkDeleteMutation = useMutation({
    mutationFn: bulkDeleteBookmarks,
    onSuccess: async (res) => {
      setBulkError(undefined)
      clearSelection()
      await refreshCaches()
      showToast(`Deleted ${res.affected} ${res.affected === 1 ? 'bookmark' : 'bookmarks'}.`)
    },
    onError: (err) => setBulkError(asApiError(err)),
  })

  const statusMutation = useMutation({
    mutationFn: ({ id, input }: { id: string; input: BookmarkStatusInput }) => updateBookmarkStatus(id, input),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: bookmarkKeys.all })
    },
    onError: (err) => {
      showToast(asApiError(err).message, 'error')
    },
  })

  const bulkBusy =
    bulkTagsMutation.isPending || bulkVisibilityMutation.isPending || bulkDeleteMutation.isPending

  const handleRetry = () => {
    const key = resetKey
    void query.refetch().then((result) => {
      setManualFailedKey(result.isError ? key : undefined)
    })
  }

  const toggleSelect = (id: string) => {
    setSelectedIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) {
        next.delete(id)
      } else {
        next.add(id)
      }
      return next
    })
  }

  const selectAllOnPage = () => {
    if (!query.data) return
    setSelectedIds(new Set(query.data.items.map((item) => item.id)))
  }

  const handleApplyTags = () => {
    const finalAdd = mergeDraftTag(addTags, addDraft)
    const finalRemove = mergeDraftTag(removeTags, removeDraft)
    if (finalAdd.length === 0 && finalRemove.length === 0) {
      setBulkError(new ApiError(400, 'Specify at least one tag to add or remove.'))
      return
    }
    for (const tags of [finalAdd, finalRemove]) {
      if (tags.length > MAX_TAGS_PER_BOOKMARK) {
        setBulkError(new ApiError(400, `At most ${MAX_TAGS_PER_BOOKMARK} tags are allowed.`))
        return
      }
      for (const tag of tags) {
        const validationError = validateTagName(tag)
        if (validationError) {
          setBulkError(new ApiError(400, validationError))
          return
        }
      }
    }
    setBulkError(undefined)
    bulkTagsMutation.mutate({
      bookmarkIds: [...selectedIds],
      addTags: finalAdd,
      removeTags: finalRemove,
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

  const listPath = (toPage: number) => `/${toListSearch(filters, toPage, tab)}`
  // A changed condition starts again from the first page.
  const changeFilters = (changed: BookmarkFilters, replace?: boolean) =>
    setSearchParams(toListSearch(changed, 1, tab), { replace })
  const changeTab = (nextTab: BookmarkTab) =>
    setSearchParams(toListSearch(filters, 1, nextTab))
  const handleTagClick = (tagName: string) => {
    const nextTags = filters.tags.includes(tagName) ? filters.tags : [...filters.tags, tagName]
    changeFilters({ ...filters, tags: nextTags, untagged: undefined })
  }

  const emptyMessage = hasFilters(filters)
    ? 'No bookmarks match.'
    : tab === 'unread'
      ? 'No unread bookmarks.'
      : tab === 'archived'
        ? 'No archived bookmarks.'
        : 'No bookmarks yet.'

  const tabs: { value: BookmarkTab; label: string }[] = [
    { value: 'all', label: 'All' },
    { value: 'unread', label: 'Unread' },
    { value: 'archived', label: 'Archived' },
  ]

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-2">
        <h1 className="text-xl font-semibold">Bookmarks</h1>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setSelecting((prev) => !prev)
              setBulkError(undefined)
              clearSelection()
            }}
            className="rounded border border-line-strong bg-surface px-3 py-1 text-sm text-ink hover:bg-surface-subtle"
          >
            {selecting ? 'Done selecting' : 'Select'}
          </button>
          <Link
            to="/bookmarks/new"
            className="rounded bg-accent px-3 py-1 text-sm text-accent-ink hover:bg-accent-hover"
          >
            Add bookmark
          </Link>
        </div>
      </div>

      <div role="tablist" aria-label="Bookmark status" className="flex gap-1 border-b border-line">
        {tabs.map((item) => {
          const active = tab === item.value
          return (
            <button
              key={item.value}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => changeTab(item.value)}
              className={
                active
                  ? 'border-b-2 border-accent px-3 py-2 text-sm font-medium text-ink'
                  : 'border-b-2 border-transparent px-3 py-2 text-sm text-ink-muted hover:text-ink'
              }
            >
              {item.label}
            </button>
          )
        })}
      </div>

      <BookmarkSearch filters={filters} onChange={changeFilters} />

      {selecting && (
        <section
          aria-label="Bulk actions"
          className="space-y-3 rounded border border-line-strong bg-surface-subtle p-3 text-sm"
        >
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium">{selectedIds.size} selected</span>
            <button
              type="button"
              disabled={!query.data?.items.length || bulkBusy}
              onClick={selectAllOnPage}
              className="rounded border border-line-strong bg-surface px-2.5 py-1 text-xs text-ink hover:bg-surface-subtle disabled:opacity-50"
            >
              Select all on page
            </button>
            <button
              type="button"
              disabled={selectedIds.size === 0 || bulkBusy}
              onClick={clearSelection}
              className="rounded border border-line-strong bg-surface px-2.5 py-1 text-xs text-ink hover:bg-surface-subtle disabled:opacity-50"
            >
              Clear selection
            </button>
          </div>

          {bulkError && <ErrorNotice error={bulkError} />}

          {selectedIds.size > 0 && (
            <div className="space-y-3 border-t border-line pt-3">
              <div className="grid gap-3 sm:grid-cols-2">
                <TagInput
                  label="Tags to add"
                  value={addTags}
                  onChange={setAddTags}
                  draft={addDraft}
                  onDraftChange={setAddDraft}
                />
                <TagInput
                  label="Tags to remove"
                  value={removeTags}
                  onChange={setRemoveTags}
                  draft={removeDraft}
                  onDraftChange={setRemoveDraft}
                />
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={bulkBusy}
                  onClick={handleApplyTags}
                  className="rounded bg-accent px-3 py-1 text-xs text-accent-ink hover:bg-accent-hover disabled:opacity-50"
                >
                  Apply tags
                </button>
                <button
                  type="button"
                  disabled={bulkBusy}
                  onClick={() =>
                    bulkVisibilityMutation.mutate({ bookmarkIds: [...selectedIds], isPublic: true })
                  }
                  className="rounded border border-line-strong bg-surface px-3 py-1 text-xs text-ink hover:bg-surface-subtle disabled:opacity-50"
                >
                  Make public
                </button>
                <button
                  type="button"
                  disabled={bulkBusy}
                  onClick={() =>
                    bulkVisibilityMutation.mutate({ bookmarkIds: [...selectedIds], isPublic: false })
                  }
                  className="rounded border border-line-strong bg-surface px-3 py-1 text-xs text-ink hover:bg-surface-subtle disabled:opacity-50"
                >
                  Make private
                </button>
                {!confirmingDelete ? (
                  <button
                    type="button"
                    disabled={bulkBusy}
                    onClick={() => setConfirmingDelete(true)}
                    className="rounded border border-line-strong bg-surface px-3 py-1 text-xs text-danger-text hover:bg-surface-subtle disabled:opacity-50"
                  >
                    Delete selected
                  </button>
                ) : (
                  <>
                    <button
                      type="button"
                      disabled={bulkBusy}
                      onClick={() => bulkDeleteMutation.mutate([...selectedIds])}
                      className="rounded bg-danger-bg px-3 py-1 text-xs text-danger-text hover:opacity-90 disabled:opacity-50"
                    >
                      Confirm delete ({selectedIds.size})
                    </button>
                    <button
                      type="button"
                      disabled={bulkBusy}
                      onClick={() => setConfirmingDelete(false)}
                      className="rounded border border-line-strong bg-surface px-3 py-1 text-xs text-ink hover:bg-surface-subtle disabled:opacity-50"
                    >
                      Cancel
                    </button>
                  </>
                )}
              </div>
            </div>
          )}
        </section>
      )}

      {/* Retrying cannot make rejected conditions valid. */}
      {displayError && <ErrorNotice error={displayError} onRetry={problem ? undefined : handleRetry} />}
      {!problem && query.isLoading && <BookmarkListSkeleton />}

      {!problem && query.data && (
        <PaginatedBookmarkList
          data={query.data}
          page={page}
          pageTo={listPath}
          showMetaStatus
          showStatus
          emptyMessage={emptyMessage}
          onTagClick={handleTagClick}
          selection={selecting ? { selectedIds, onToggle: toggleSelect } : undefined}
          renderActions={(bookmark) => {
            const label = bookmark.customTitle || bookmark.page.title || bookmark.page.url
            const isRead = bookmark.readAt != null
            const isArchived = bookmark.archivedAt != null
            const isPinned = Boolean(bookmark.isPinned)
            const busy = statusMutation.isPending && statusMutation.variables?.id === bookmark.id
            return (
              <span className="inline-flex flex-wrap items-center gap-3">
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => statusMutation.mutate({ id: bookmark.id, input: { isPinned: !isPinned } })}
                  aria-label={`${isPinned ? 'Unpin' : 'Pin'} ${label}`}
                  className="underline disabled:opacity-50"
                >
                  {isPinned ? 'Unpin' : 'Pin'}
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => statusMutation.mutate({ id: bookmark.id, input: { isRead: !isRead } })}
                  aria-label={`${isRead ? 'Mark unread' : 'Mark read'} ${label}`}
                  className="underline disabled:opacity-50"
                >
                  {isRead ? 'Mark unread' : 'Mark read'}
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => statusMutation.mutate({ id: bookmark.id, input: { isArchived: !isArchived } })}
                  aria-label={`${isArchived ? 'Unarchive' : 'Archive'} ${label}`}
                  className="underline disabled:opacity-50"
                >
                  {isArchived ? 'Unarchive' : 'Archive'}
                </button>
                <Link
                  to={`/bookmarks/${bookmark.id}`}
                  state={{ listSearch: toListSearch(filters, page, tab) }}
                  aria-label={`Edit ${label}`}
                  className="underline"
                >
                  Edit
                </Link>
              </span>
            )
          }}
        />
      )}
    </div>
  )
}
