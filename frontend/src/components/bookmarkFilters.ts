// The search conditions of the bookmark list, kept in the query string of its
// URL so that reloading or sharing it shows the same result. The names are
// those of the API.
import type { BookmarkFilters } from '../api/bookmarks'

// The limits of the backend. Both count characters, not UTF-16 code units.
const MAX_QUERY_LENGTH = 200
const MAX_TAG_LENGTH = 100

export type BookmarkTab = 'all' | 'unread' | 'archived'

export const noFilters: BookmarkFilters = { q: '', tag: '' }

export function parseTab(params: URLSearchParams): BookmarkTab {
  const tab = params.get('tab')
  if (tab === 'unread' || tab === 'archived') return tab
  return 'all'
}

export function tabToApiFilters(tab: BookmarkTab): { isRead?: boolean; isArchived: boolean } {
  if (tab === 'unread') return { isRead: false, isArchived: false }
  if (tab === 'archived') return { isArchived: true }
  return { isArchived: false }
}

export function parseFilters(params: URLSearchParams): BookmarkFilters {
  const rate = params.get('rate') ?? ''
  return {
    q: (params.get('q') ?? '').trim(),
    tag: (params.get('tag') ?? '').trim(),
    rate: /^[1-5]$/.test(rate) ? Number(rate) : undefined,
  }
}

export function hasFilters({ q, tag, rate }: BookmarkFilters): boolean {
  return q !== '' || tag !== '' || rate !== undefined
}

/** The query string of the list URL, empty for the unfiltered first page. */
export function toListSearch({ q, tag, rate }: BookmarkFilters, page = 1, tab: BookmarkTab = 'all'): string {
  const params = new URLSearchParams()
  if (tab !== 'all') params.set('tab', tab)
  if (q) params.set('q', q)
  if (tag) params.set('tag', tag)
  if (rate) params.set('rate', String(rate))
  if (page > 1) params.set('page', String(page))
  const search = params.toString()
  return search && `?${search}`
}

// The generated request validation of the backend answers without a message
// that can be shown, so what it rejects is checked here first.
export function validateFilters({ q, tag }: BookmarkFilters): string | undefined {
  if ([...q].length > MAX_QUERY_LENGTH) return `The search text must be at most ${MAX_QUERY_LENGTH} characters.`
  if ([...tag].length > MAX_TAG_LENGTH) return `The tag must be at most ${MAX_TAG_LENGTH} characters.`
}
