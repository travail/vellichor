import { apiFetch, type Schemas } from './client'

export type Bookmark = Schemas['Bookmark']
export type BookmarkInput = Schemas['BookmarkInput']
export type BookmarkList = Schemas['BookmarkList']

export function listBookmarks(
  { page, limit }: { page: number; limit: number },
  signal?: AbortSignal,
): Promise<BookmarkList> {
  const query = new URLSearchParams({ page: String(page), limit: String(limit) })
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

export function deleteBookmark(id: string): Promise<void> {
  return apiFetch<void>(bookmarkPath(id), { method: 'DELETE' })
}

export function createBookmark(input: BookmarkInput): Promise<Bookmark> {
  return apiFetch<Bookmark>('/bookmarks', { method: 'POST', json: input })
}
