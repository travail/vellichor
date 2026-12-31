import { apiFetch, type Schemas } from './client'

export type ManagedTag = Schemas['ManagedTag']
export type ManagedTagList = Schemas['ManagedTagList']
export type TagSort = 'name' | 'count'

/** The tags used by the bookmarks of the signed-in user, ordered by name. */
export function listTags(q?: string, signal?: AbortSignal): Promise<Schemas['TagList']> {
  const path = q ? `/tags?${new URLSearchParams({ q })}` : '/tags'
  return apiFetch<Schemas['TagList']>(path, { signal })
}

/** Lists the signed-in user's tags with owner-scoped bookmark counts. */
export function listManagedTags(
  { q, sort }: { q?: string; sort?: TagSort } = {},
  signal?: AbortSignal,
): Promise<ManagedTagList> {
  const query = new URLSearchParams()
  if (q) query.set('q', q)
  if (sort) query.set('sort', sort)
  const suffix = query.toString()
  return apiFetch<ManagedTagList>(suffix ? `/tags/manage?${suffix}` : '/tags/manage', { signal })
}

export function renameTag(id: string, name: string): Promise<ManagedTag> {
  return apiFetch<ManagedTag>(`/tags/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    json: { name },
  })
}

export function mergeTags(sourceTagIds: string[], targetName: string): Promise<ManagedTag> {
  return apiFetch<ManagedTag>('/tags/merge', {
    method: 'POST',
    json: { sourceTagIds, targetName },
  })
}

export function deleteTag(id: string): Promise<void> {
  return apiFetch<void>(`/tags/${encodeURIComponent(id)}`, { method: 'DELETE' })
}
