import { apiFetch, type Schemas } from './client'

export type Bookmark = Schemas['Bookmark']
export type BookmarkInput = Schemas['BookmarkInput']
export type BookmarkList = Schemas['BookmarkList']
export type BookmarkStatusInput = Schemas['BookmarkStatusInput']

/** An empty q or tag, and a missing rate, do not filter. rate is a minimum. */
export interface BookmarkFilters {
  q: string
  tag: string
  rate?: number
}

export interface ListBookmarksParams extends Partial<BookmarkFilters> {
  page: number
  limit: number
  isRead?: boolean
  isArchived?: boolean
  isPinned?: boolean
}

export function listBookmarks(
  { page, limit, q, tag, rate, isRead, isArchived, isPinned }: ListBookmarksParams,
  signal?: AbortSignal,
): Promise<BookmarkList> {
  const query = new URLSearchParams({ page: String(page), limit: String(limit) })
  if (q) query.set('q', q)
  if (tag) query.set('tag', tag)
  if (rate) query.set('rate', String(rate))
  if (isRead !== undefined) query.set('isRead', String(isRead))
  if (isArchived !== undefined) query.set('isArchived', String(isArchived))
  if (isPinned !== undefined) query.set('isPinned', String(isPinned))
  return apiFetch<BookmarkList>(`/bookmarks?${query}`, { signal })
}

const bookmarkPath = (id: string) => `/bookmarks/${encodeURIComponent(id)}`

export function getBookmark(id: string, signal?: AbortSignal): Promise<Bookmark> {
  return apiFetch<Bookmark>(bookmarkPath(id), { signal })
}

/** Replaces tags, rate, note and visibility; url must be the bookmarked one. */
export function updateBookmark(id: string, input: BookmarkInput): Promise<Bookmark> {
  return apiFetch<Bookmark>(bookmarkPath(id), { method: 'PUT', json: input })
}

export function updateBookmarkStatus(id: string, input: BookmarkStatusInput): Promise<Bookmark> {
  return apiFetch<Bookmark>(`${bookmarkPath(id)}/status`, { method: 'PATCH', json: input })
}

export function deleteBookmark(id: string): Promise<void> {
  return apiFetch<void>(bookmarkPath(id), { method: 'DELETE' })
}

export function createBookmark(input: BookmarkInput): Promise<Bookmark> {
  return apiFetch<Bookmark>('/bookmarks', { method: 'POST', json: input })
}

export function refreshBookmarkMeta(id: string): Promise<Bookmark> {
  return apiFetch<Bookmark>(`${bookmarkPath(id)}/refresh-meta`, { method: 'POST' })
}

export type BulkOperationResult = Schemas['BulkOperationResult']

export function bulkUpdateBookmarkTags(input: {
  bookmarkIds: string[]
  addTags?: string[]
  removeTags?: string[]
}): Promise<BulkOperationResult> {
  return apiFetch<BulkOperationResult>('/bookmarks/bulk/tags', { method: 'POST', json: input })
}

export function bulkUpdateBookmarkVisibility(input: {
  bookmarkIds: string[]
  isPublic: boolean
}): Promise<BulkOperationResult> {
  return apiFetch<BulkOperationResult>('/bookmarks/bulk/visibility', { method: 'POST', json: input })
}

export function bulkDeleteBookmarks(bookmarkIds: string[]): Promise<BulkOperationResult> {
  return apiFetch<BulkOperationResult>('/bookmarks/bulk/delete', { method: 'POST', json: { bookmarkIds } })
}
