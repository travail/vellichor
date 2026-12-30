import { describe, expect, it, vi } from 'vitest'
import {
  clearResourceCache,
  deleteCachedResource,
  getCachedResource,
  invalidateBookmarksCache,
  invalidateResourceCache,
  isCacheFresh,
  setCachedResource,
} from './resourceCache'

describe('resourceCache', () => {
  it('stores and retrieves cached resources with freshness checks', () => {
    vi.useFakeTimers()
    setCachedResource('bookmarks:list:1', ['a'])

    const entry = getCachedResource<string[]>('bookmarks:list:1')
    expect(entry?.data).toEqual(['a'])
    expect(entry && isCacheFresh(entry, 30_000)).toBe(true)

    vi.advanceTimersByTime(30_000)
    expect(entry && isCacheFresh(entry, 30_000)).toBe(false)
    vi.useRealTimers()
  })

  it('marks matching prefix entries as invalidated', () => {
    setCachedResource('bookmarks:list:1', 'list')
    setCachedResource('bookmarks:detail:b1', 'detail')

    invalidateResourceCache('bookmarks:list:')

    const listEntry = getCachedResource<string>('bookmarks:list:1')
    const detailEntry = getCachedResource<string>('bookmarks:detail:b1')
    expect(listEntry && isCacheFresh(listEntry, 60_000)).toBe(false)
    expect(detailEntry && isCacheFresh(detailEntry, 60_000)).toBe(true)
  })

  it('invalidates list, tags, and public bookmark prefixes together', () => {
    setCachedResource('bookmarks:list:1', 1)
    setCachedResource('tags:list:', 2)
    setCachedResource('public-bookmarks:alice:1', 3)
    setCachedResource('bookmarks:detail:b1', 4)

    invalidateBookmarksCache()

    expect(getCachedResource('bookmarks:list:1')?.invalidated).toBe(true)
    expect(getCachedResource('tags:list:')?.invalidated).toBe(true)
    expect(getCachedResource('public-bookmarks:alice:1')?.invalidated).toBe(true)
    expect(getCachedResource('bookmarks:detail:b1')?.invalidated).toBe(false)
  })

  it('deletes a single entry and clears all entries', () => {
    setCachedResource('bookmarks:detail:b1', 1)
    setCachedResource('bookmarks:detail:b2', 2)

    deleteCachedResource('bookmarks:detail:b1')
    expect(getCachedResource('bookmarks:detail:b1')).toBeUndefined()
    expect(getCachedResource('bookmarks:detail:b2')?.data).toBe(2)

    clearResourceCache()
    expect(getCachedResource('bookmarks:detail:b2')).toBeUndefined()
  })
})
