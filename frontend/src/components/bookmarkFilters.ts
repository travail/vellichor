// The search conditions of the bookmark list, kept in the query string of its
// URL so that reloading or sharing it shows the same result. The names are
// those of the API.
import type { BookmarkFilters, BookmarkSort, MetaStatus, TagMode } from '../api/bookmarks'

// The limits of the backend. All count characters, not UTF-16 code units.
const MAX_QUERY_LENGTH = 200
const MAX_TAG_LENGTH = 100
const MAX_TAGS_COUNT = 50
const MAX_DOMAIN_LENGTH = 255

export type BookmarkTab = 'all' | 'unread' | 'archived'

export const noFilters: BookmarkFilters = {
  q: '',
  tags: [],
  tagMode: 'and',
  domain: '',
  sort: 'created_desc',
}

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

function parseBoolParam(value: string | null): boolean | undefined {
  if (value === 'true') return true
  if (value === 'false') return false
  return undefined
}

function parseMetaStatus(value: string | null): MetaStatus | undefined {
  if (value === 'pending' || value === 'fetched' || value === 'failed') return value
  return undefined
}

function parseSort(value: string | null): BookmarkSort {
  if (
    value === 'created_desc' ||
    value === 'created_asc' ||
    value === 'updated_desc' ||
    value === 'updated_asc' ||
    value === 'rate_desc' ||
    value === 'rate_asc'
  ) {
    return value
  }
  return 'created_desc'
}

function parseTagMode(value: string | null): TagMode {
  return value === 'or' ? 'or' : 'and'
}

function hasControlChar(value: string): boolean {
  for (const ch of value) {
    const code = ch.codePointAt(0) ?? 0
    if (code <= 0x1f || (code >= 0x7f && code <= 0x9f)) return true
  }
  return false
}

export function parseFilters(params: URLSearchParams): BookmarkFilters {
  const rate = params.get('rate') ?? ''
  const seen = new Set<string>()
  const tags: string[] = []
  // Support both ?tags=a&tags=b and legacy ?tag=a, deduplicated in order.
  for (const raw of [...params.getAll('tags'), ...params.getAll('tag')]) {
    const trimmed = raw.trim()
    if (trimmed !== '' && !seen.has(trimmed)) {
      seen.add(trimmed)
      tags.push(trimmed)
    }
  }
  return {
    q: (params.get('q') ?? '').trim(),
    tags,
    tagMode: parseTagMode(params.get('tagMode')),
    untagged: parseBoolParam(params.get('untagged')),
    rate: /^[1-5]$/.test(rate) ? Number(rate) : undefined,
    isPublic: parseBoolParam(params.get('isPublic')),
    metaStatus: parseMetaStatus(params.get('metaStatus')),
    domain: (params.get('domain') ?? '').trim(),
    sort: parseSort(params.get('sort')),
  }
}

export function hasFilters({
  q,
  tags,
  tagMode,
  untagged,
  rate,
  isPublic,
  metaStatus,
  domain,
  sort,
}: BookmarkFilters): boolean {
  return (
    q !== '' ||
    tags.length > 0 ||
    tagMode !== 'and' ||
    untagged !== undefined ||
    rate !== undefined ||
    isPublic !== undefined ||
    metaStatus !== undefined ||
    domain !== '' ||
    sort !== 'created_desc'
  )
}

/** The query string of the list URL, empty for the unfiltered first page. */
export function toListSearch(
  { q, tags, tagMode, untagged, rate, isPublic, metaStatus, domain, sort }: BookmarkFilters,
  page = 1,
  tab: BookmarkTab = 'all',
): string {
  const params = new URLSearchParams()
  if (tab !== 'all') params.set('tab', tab)
  if (q) params.set('q', q)
  for (const tag of tags) params.append('tags', tag)
  if (tagMode !== 'and') params.set('tagMode', tagMode)
  if (untagged !== undefined) params.set('untagged', String(untagged))
  if (rate) params.set('rate', String(rate))
  if (isPublic !== undefined) params.set('isPublic', String(isPublic))
  if (metaStatus) params.set('metaStatus', metaStatus)
  if (domain) params.set('domain', domain)
  if (sort !== 'created_desc') params.set('sort', sort)
  if (page > 1) params.set('page', String(page))
  const search = params.toString()
  return search && `?${search}`
}

// The generated request validation of the backend answers without a message
// that can be shown, so what it rejects is checked here first.
export function validateFilters({ q, tags, domain }: BookmarkFilters): string | undefined {
  if ([...q].length > MAX_QUERY_LENGTH) return `The search text must be at most ${MAX_QUERY_LENGTH} characters.`
  if (tags.length > MAX_TAGS_COUNT) return `At most ${MAX_TAGS_COUNT} tags are allowed.`
  for (const tag of tags) {
    if ([...tag].length > MAX_TAG_LENGTH) return `Each tag must be at most ${MAX_TAG_LENGTH} characters.`
    if (hasControlChar(tag)) return 'Tags must not contain control characters.'
  }
  if ([...domain].length > MAX_DOMAIN_LENGTH) return `The domain must be at most ${MAX_DOMAIN_LENGTH} characters.`
  if (hasControlChar(domain)) return 'The domain must not contain control characters.'
}
