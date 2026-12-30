import { apiFetch, type Schemas } from './client'

/** The tags used by the bookmarks of the signed-in user, ordered by name. */
export function listTags(q?: string, signal?: AbortSignal): Promise<Schemas['TagList']> {
  const path = q ? `/tags?${new URLSearchParams({ q })}` : '/tags'
  return apiFetch<Schemas['TagList']>(path, { signal })
}
