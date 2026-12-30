interface CacheEntry<T = unknown> {
  data: T
  updatedAt: number
  invalidated: boolean
}

export const BOOKMARKS_LIST_CACHE_PREFIX = 'bookmarks:list:'
export const BOOKMARK_DETAIL_CACHE_PREFIX = 'bookmarks:detail:'
export const TAGS_LIST_CACHE_PREFIX = 'tags:list:'
export const PUBLIC_BOOKMARKS_CACHE_PREFIX = 'public-bookmarks:'

const store = new Map<string, CacheEntry>()

export function bookmarkDetailCacheKey(id: string): string {
  return `${BOOKMARK_DETAIL_CACHE_PREFIX}${id}`
}

export function getCachedResource<T>(key: string): CacheEntry<T> | undefined {
  return store.get(key) as CacheEntry<T> | undefined
}

export function setCachedResource<T>(key: string, data: T): void {
  store.set(key, { data, updatedAt: Date.now(), invalidated: false })
}

export function isCacheFresh(entry: CacheEntry, staleTimeMs: number): boolean {
  if (entry.invalidated) return false
  return Date.now() - entry.updatedAt < staleTimeMs
}

export function invalidateResourceCache(prefix: string): void {
  for (const [key, entry] of store) {
    if (key.startsWith(prefix)) {
      store.set(key, { ...entry, invalidated: true })
    }
  }
}

export function deleteCachedResource(key: string): void {
  store.delete(key)
}

export function clearResourceCache(): void {
  store.clear()
}

export function invalidateBookmarksCache(): void {
  invalidateResourceCache(BOOKMARKS_LIST_CACHE_PREFIX)
  invalidateResourceCache(TAGS_LIST_CACHE_PREFIX)
  invalidateResourceCache(PUBLIC_BOOKMARKS_CACHE_PREFIX)
}
