import { describe, expect, it } from 'vitest'
import { createQueryClient } from './queryClient'
import {
  accountKeys,
  bookmarkKeys,
  invalidateBookmarksQueries,
  publicBookmarkKeys,
  signUpKeys,
  tagKeys,
} from './queryKeys'

describe('queryKeys', () => {
  it('builds hierarchical keys with normalized optional rate and tab', () => {
    expect(bookmarkKeys.list({ page: 1, limit: 20, q: 'go', tag: '' })).toEqual([
      'bookmarks',
      'list',
      { page: 1, limit: 20, q: 'go', tag: '', rate: null, tab: 'all' },
    ])
    expect(bookmarkKeys.list({ page: 2, limit: 20, q: '', tag: 'web', rate: 5, tab: 'unread' })).toEqual([
      'bookmarks',
      'list',
      { page: 2, limit: 20, q: '', tag: 'web', rate: 5, tab: 'unread' },
    ])
    expect(bookmarkKeys.detail('b1')).toEqual(['bookmarks', 'detail', 'b1'])
    expect(tagKeys.list('go')).toEqual(['tags', 'list', 'go'])
    expect(tagKeys.manage({ q: 'go', sort: 'count' })).toEqual(['tags', 'manage', { q: 'go', sort: 'count' }])
    expect(publicBookmarkKeys.list('alice', 1, 20)).toEqual(['public-bookmarks', 'list', 'alice', 1, 20])
    expect(accountKeys.me()).toEqual(['account', 'me'])
    expect(signUpKeys.verify('tok')).toEqual(['signup', 'verify', 'tok'])
  })

  it('invalidates list, tag, and public bookmark queries without invalidating details', async () => {
    const client = createQueryClient()
    const listKey = bookmarkKeys.list({ page: 1, limit: 20, q: '', tag: '' })
    const tagKey = tagKeys.list('')
    const publicKey = publicBookmarkKeys.list('alice', 1, 20)
    const detailKey = bookmarkKeys.detail('b1')

    client.setQueryData(listKey, { items: [], total: 0 })
    client.setQueryData(tagKey, { items: [] })
    client.setQueryData(publicKey, { items: [], total: 0 })
    client.setQueryData(detailKey, { id: 'b1' })

    await invalidateBookmarksQueries(client)

    expect(client.getQueryState(listKey)?.isInvalidated).toBe(true)
    expect(client.getQueryState(tagKey)?.isInvalidated).toBe(true)
    expect(client.getQueryState(publicKey)?.isInvalidated).toBe(true)
    expect(client.getQueryState(detailKey)?.isInvalidated).toBe(false)
  })
})
