import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { asApiError } from '../api/asApiError'
import { ApiError } from '../api/client'
import { bookmarkKeys, invalidateBookmarksQueries, tagKeys } from '../api/queryKeys'
import { deleteTag, listManagedTags, mergeTags, renameTag, type ManagedTag, type TagSort } from '../api/tags'
import { noFilters, toListSearch } from '../components/bookmarkFilters'
import { validateTagName } from '../components/bookmarkForm'
import { ErrorNotice } from '../components/ErrorNotice'
import { useToast } from '../components/toast-context'

export function TagManagementPage() {
  const queryClient = useQueryClient()
  const { showToast } = useToast()

  const [q, setQ] = useState('')
  const [sort, setSort] = useState<TagSort>('name')
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [deletingId, setDeletingId] = useState<string | null>(null)
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set())
  const [mergeTarget, setMergeTarget] = useState('')
  const [actionError, setActionError] = useState<ApiError>()

  const trimmedQ = q.trim()
  const [selectionScope, setSelectionScope] = useState(trimmedQ)
  if (selectionScope !== trimmedQ) {
    setSelectionScope(trimmedQ)
    setSelectedIds(new Set())
    setActionError(undefined)
  }

  const query = useQuery({
    queryKey: tagKeys.manage({ q: trimmedQ, sort }),
    queryFn: ({ signal }) => listManagedTags({ q: trimmedQ || undefined, sort }, signal),
  })

  const refreshCaches = async () => {
    await Promise.all([
      invalidateBookmarksQueries(queryClient),
      queryClient.invalidateQueries({ queryKey: bookmarkKeys.all }),
    ])
  }

  const renameMutation = useMutation({
    mutationFn: ({ id, name }: { id: string; name: string }) => renameTag(id, name),
    onSuccess: async (updated) => {
      setActionError(undefined)
      setRenamingId(null)
      setRenameValue('')
      await refreshCaches()
      showToast(`Renamed tag to "${updated.name}".`)
    },
    onError: (err) => {
      const apiErr = asApiError(err)
      if (apiErr.status === 409) {
        setActionError(new ApiError(409, `${apiErr.message} Select the tags and use Merge instead.`))
      } else {
        setActionError(apiErr)
      }
    },
  })

  const mergeMutation = useMutation({
    mutationFn: ({ sourceIds, targetName }: { sourceIds: string[]; targetName: string }) =>
      mergeTags(sourceIds, targetName),
    onSuccess: async (merged) => {
      setActionError(undefined)
      setSelectedIds(new Set())
      setMergeTarget('')
      await refreshCaches()
      showToast(`Merged selected tags into "${merged.name}".`)
    },
    onError: (err) => setActionError(asApiError(err)),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteTag(id),
    onSuccess: async (_, id) => {
      setActionError(undefined)
      setDeletingId(null)
      setSelectedIds((prev) => {
        if (!prev.has(id)) return prev
        const next = new Set(prev)
        next.delete(id)
        return next
      })
      await refreshCaches()
      showToast('Deleted tag from your bookmarks.')
    },
    onError: (err) => setActionError(asApiError(err)),
  })

  const busy = renameMutation.isPending || mergeMutation.isPending || deleteMutation.isPending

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

  const startRename = (tag: ManagedTag) => {
    setActionError(undefined)
    setDeletingId(null)
    setRenamingId(tag.id)
    setRenameValue(tag.name)
  }

  const handleRenameSubmit = (event: FormEvent, id: string) => {
    event.preventDefault()
    const trimmed = renameValue.trim()
    if (!trimmed) {
      setActionError(new ApiError(400, 'Tag name must not be empty.'))
      return
    }
    const validationError = validateTagName(trimmed)
    if (validationError) {
      setActionError(new ApiError(400, validationError))
      return
    }
    renameMutation.mutate({ id, name: trimmed })
  }

  const handleMergeSubmit = (event: FormEvent) => {
    event.preventDefault()
    const trimmed = mergeTarget.trim()
    if (!trimmed) {
      setActionError(new ApiError(400, 'Target tag name must not be empty.'))
      return
    }
    const validationError = validateTagName(trimmed)
    if (validationError) {
      setActionError(new ApiError(400, validationError))
      return
    }
    mergeMutation.mutate({ sourceIds: [...selectedIds], targetName: trimmed })
  }

  const items = query.data?.items ?? []

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Tags</h1>
        <Link to="/" className="text-sm underline">
          Back to bookmarks
        </Link>
      </div>

      <div className="flex flex-wrap items-end gap-3">
        <label className="min-w-48 flex-1 text-sm">
          <span className="block text-ink-muted">Filter tags</span>
          <input
            type="search"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="Search tag name…"
            className="mt-1 w-full rounded border border-line-strong bg-surface px-3 py-1.5 text-sm text-ink"
          />
        </label>
        <label className="text-sm">
          <span className="block text-ink-muted">Sort by</span>
          <select
            value={sort}
            onChange={(e) => setSort(e.target.value as TagSort)}
            className="mt-1 rounded border border-line-strong bg-surface px-3 py-1.5 text-sm text-ink"
          >
            <option value="name">Name (A–Z)</option>
            <option value="count">Usage count</option>
          </select>
        </label>
      </div>

      {actionError && <ErrorNotice error={actionError} />}
      {query.isError && <ErrorNotice error={asApiError(query.error)} onRetry={() => void query.refetch()} />}

      {selectedIds.size >= 1 && (
        <form
          onSubmit={handleMergeSubmit}
          aria-label="Merge selected tags"
          className="flex flex-wrap items-end gap-2 rounded border border-line-strong bg-surface-subtle p-3"
        >
          <span className="self-center text-sm font-medium">{selectedIds.size} selected</span>
          <label className="min-w-48 flex-1 text-sm">
            <span className="block text-ink-muted">Merge into tag name</span>
            <input
              type="text"
              value={mergeTarget}
              onChange={(e) => setMergeTarget(e.target.value)}
              placeholder="Target tag name"
              className="mt-1 w-full rounded border border-line-strong bg-surface px-2 py-1 text-sm text-ink"
            />
          </label>
          <button
            type="submit"
            disabled={busy}
            className="rounded bg-accent px-3 py-1.5 text-sm text-accent-ink hover:bg-accent-hover disabled:opacity-50"
          >
            Merge tags
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => setSelectedIds(new Set())}
            className="rounded border border-line-strong bg-surface px-3 py-1.5 text-sm text-ink hover:bg-surface-subtle disabled:opacity-50"
          >
            Clear
          </button>
        </form>
      )}

      {query.isLoading && <p className="text-sm text-ink-muted">Loading tags…</p>}
      {query.data && items.length === 0 && (
        <p className="text-ink-muted">{trimmedQ ? 'No tags match.' : 'No tags yet.'}</p>
      )}

      {items.length > 0 && (
        <ul className="divide-y divide-line">
          {items.map((tag) => (
            <li key={tag.id} className="space-y-2 py-3">
              <div className="flex flex-wrap items-center gap-3">
                <input
                  type="checkbox"
                  checked={selectedIds.has(tag.id)}
                  onChange={() => toggleSelect(tag.id)}
                  aria-label={`Select tag ${tag.name}`}
                  className="h-4 w-4 rounded border-line-strong"
                />
                <Link
                  to={`/${toListSearch({ ...noFilters, tags: [tag.name] })}`}
                  className="font-medium break-all underline"
                >
                  {tag.name}
                </Link>
                <span className="text-xs text-ink-muted">
                  {tag.bookmarkCount} {tag.bookmarkCount === 1 ? 'bookmark' : 'bookmarks'}
                </span>
                <div className="ml-auto flex items-center gap-2 text-xs">
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => startRename(tag)}
                    className="rounded border border-line-strong bg-surface px-2 py-1 text-ink hover:bg-surface-subtle disabled:opacity-50"
                  >
                    Rename
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => {
                      setActionError(undefined)
                      setRenamingId(null)
                      setDeletingId(tag.id)
                    }}
                    className="rounded border border-line-strong bg-surface px-2 py-1 text-danger-text hover:bg-surface-subtle disabled:opacity-50"
                  >
                    Delete
                  </button>
                </div>
              </div>

              {renamingId === tag.id && (
                <form
                  onSubmit={(e) => handleRenameSubmit(e, tag.id)}
                  className="flex flex-wrap items-center gap-2 pl-7"
                >
                  <input
                    type="text"
                    aria-label={`New name for ${tag.name}`}
                    value={renameValue}
                    onChange={(e) => setRenameValue(e.target.value)}
                    className="min-w-48 flex-1 rounded border border-line-strong bg-surface px-2 py-1 text-sm text-ink"
                  />
                  <button
                    type="submit"
                    disabled={busy}
                    className="rounded bg-accent px-3 py-1 text-xs text-accent-ink hover:bg-accent-hover disabled:opacity-50"
                  >
                    Save
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setRenamingId(null)}
                    className="rounded border border-line-strong bg-surface px-3 py-1 text-xs text-ink hover:bg-surface-subtle disabled:opacity-50"
                  >
                    Cancel
                  </button>
                </form>
              )}

              {deletingId === tag.id && (
                <div className="flex flex-wrap items-center gap-2 pl-7 text-xs">
                  <span className="text-ink-muted">Remove "{tag.name}" from your bookmarks?</span>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => deleteMutation.mutate(tag.id)}
                    className="rounded bg-danger-bg px-2.5 py-1 text-danger-text hover:opacity-90 disabled:opacity-50"
                  >
                    Confirm delete
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setDeletingId(null)}
                    className="rounded border border-line-strong bg-surface px-2.5 py-1 text-ink hover:bg-surface-subtle disabled:opacity-50"
                  >
                    Cancel
                  </button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
