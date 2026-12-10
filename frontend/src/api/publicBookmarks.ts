import type { BookmarkList } from './bookmarks'
import { apiFetch } from './client'

/** The public bookmarks of a user. Needs no sign-in; memos are never returned. */
export function listPublicBookmarks(
  username: string,
  { page, limit }: { page: number; limit: number },
  signal?: AbortSignal,
): Promise<BookmarkList> {
  const query = new URLSearchParams({ page: String(page), limit: String(limit) })
  return apiFetch<BookmarkList>(`/bookmarks/@${encodeURIComponent(username)}?${query}`, { signal })
}
