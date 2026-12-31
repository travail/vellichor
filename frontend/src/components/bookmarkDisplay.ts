import type { Bookmark } from '../api/bookmarks'

/**
 * Resolves display title and description fallbacks for a bookmark.
 */
export function getBookmarkDisplay(bookmark: Pick<Bookmark, 'customTitle' | 'customDescription' | 'page'>) {
  const hasTitle = Boolean(bookmark.customTitle || bookmark.page.title)
  const displayTitle = bookmark.customTitle || bookmark.page.title || bookmark.page.url
  const displayDescription = bookmark.customDescription || bookmark.page.description || null
  return { displayTitle, hasTitle, displayDescription }
}
