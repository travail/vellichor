import { apiFetch, type Schemas } from './client'

export type Bookmark = Schemas['Bookmark']
export type BookmarkInput = Schemas['BookmarkInput']
export type BookmarkList = Schemas['BookmarkList']
export type BookmarkStatusInput = Schemas['BookmarkStatusInput']

export type TagMode = 'and' | 'or'
export type MetaStatus = 'pending' | 'fetched' | 'failed'
export type BookmarkSort =
  | 'created_desc'
  | 'created_asc'
  | 'updated_desc'
  | 'updated_asc'
  | 'rate_desc'
  | 'rate_asc'

/** Default/empty values do not filter or change the default sort order. */
export interface BookmarkFilters {
  q: string
  tags: string[]
  tagMode: TagMode
  untagged?: boolean
  rate?: number
  isPublic?: boolean
  metaStatus?: MetaStatus
  domain: string
  sort: BookmarkSort
}

export interface ListBookmarksParams extends Partial<BookmarkFilters> {
  page: number
  limit: number
  isRead?: boolean
  isArchived?: boolean
  isPinned?: boolean
}

export function listBookmarks(
  {
    page,
    limit,
    q,
    tags,
    tagMode,
    untagged,
    rate,
    isPublic,
    isRead,
    isArchived,
    isPinned,
    metaStatus,
    domain,
    sort,
  }: ListBookmarksParams,
  signal?: AbortSignal,
): Promise<BookmarkList> {
  const query = new URLSearchParams({ page: String(page), limit: String(limit) })
  if (q) query.set('q', q)
  if (tags) {
    for (const tag of tags) query.append('tags', tag)
  }
  if (tagMode && tagMode !== 'and') query.set('tagMode', tagMode)
  if (untagged !== undefined) query.set('untagged', String(untagged))
  if (rate) query.set('rate', String(rate))
  if (isPublic !== undefined) query.set('isPublic', String(isPublic))
  if (isRead !== undefined) query.set('isRead', String(isRead))
  if (isArchived !== undefined) query.set('isArchived', String(isArchived))
  if (isPinned !== undefined) query.set('isPinned', String(isPinned))
  if (metaStatus) query.set('metaStatus', metaStatus)
  if (domain) query.set('domain', domain)
  if (sort && sort !== 'created_desc') query.set('sort', sort)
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
