import { apiFetch, type Schemas } from './client'

/** The tags used by the bookmarks of the signed-in user, ordered by name. */
export function listTags(signal?: AbortSignal): Promise<Schemas['TagList']> {
  return apiFetch<Schemas['TagList']>('/tags', { signal })
}
