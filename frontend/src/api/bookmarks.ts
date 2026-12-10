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

export function createBookmark(input: BookmarkInput): Promise<Bookmark> {
  return apiFetch<Bookmark>('/bookmarks', { method: 'POST', json: input })
}
