import type { QueryClient } from '@tanstack/react-query'

import type { BookmarkTab } from '../components/bookmarkFilters'

export interface BookmarkListKeyParams {
  page: number
  limit: number
  q: string
  tag: string
  rate?: number
  tab?: BookmarkTab
}

export const bookmarkKeys = {
  all: ['bookmarks'] as const,
  lists: () => ['bookmarks', 'list'] as const,
  list: (params: BookmarkListKeyParams) =>
    [
      'bookmarks',
      'list',
      {
        page: params.page,
        limit: params.limit,
        q: params.q,
        tag: params.tag,
        rate: params.rate ?? null,
        tab: params.tab ?? 'all',
      },
    ] as const,
  details: () => ['bookmarks', 'detail'] as const,
  detail: (id: string) => ['bookmarks', 'detail', id] as const,
}

export const tagKeys = {
  all: ['tags'] as const,
  list: (query: string) => ['tags', 'list', query] as const,
  manage: (params: { q: string; sort: 'name' | 'count' }) => ['tags', 'manage', params] as const,
}

export const publicBookmarkKeys = {
  all: ['public-bookmarks'] as const,
  list: (username: string, page: number, limit: number) =>
    ['public-bookmarks', 'list', username, page, limit] as const,
}

export const accountKeys = {
  me: () => ['account', 'me'] as const,
}

export const sessionKeys = {
  all: ['sessions'] as const,
  list: () => ['sessions', 'list'] as const,
}

export const apiTokenKeys = {
  all: ['api-tokens'] as const,
  list: () => ['api-tokens', 'list'] as const,
}

export const signUpKeys = {
  verify: (token: string) => ['signup', 'verify', token] as const,
}

/**
 * Invalidates bookmark list, tag suggestion, and public bookmark caches after
 * bookmark mutations while keeping bookmark detail entries intact.
 */
export function invalidateBookmarksQueries(client: QueryClient): Promise<void> {
  return Promise.all([
    client.invalidateQueries({ queryKey: bookmarkKeys.lists() }),
    client.invalidateQueries({ queryKey: tagKeys.all }),
    client.invalidateQueries({ queryKey: publicBookmarkKeys.all }),
  ]).then(() => undefined)
}
