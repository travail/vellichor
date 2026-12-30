import { useEffect, useState } from 'react'
import { TAGS_LIST_CACHE_PREFIX } from '../api/resourceCache'
import { listTags } from '../api/tags'
import { useApiResource } from '../api/useApiResource'

const TAG_DEBOUNCE_MS = 200

/**
 * Fetches tag suggestions matching the prefix query via GET /tags?q= with
 * debouncing and in-memory caching. Only fetches while enabled is true.
 */
export function useTagSuggestions(query: string, enabled: boolean) {
  const trimmed = query.trim()
  const [debouncedQuery, setDebouncedQuery] = useState(trimmed)

  useEffect(() => {
    if (!enabled) return
    const timer = setTimeout(() => setDebouncedQuery(trimmed), TAG_DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [trimmed, enabled])

  const activeQuery = enabled ? (trimmed === '' ? '' : debouncedQuery) : ''
  const cacheKey = `${TAGS_LIST_CACHE_PREFIX}${activeQuery}`
  const { data, error, loading, reload } = useApiResource(
    (signal) => listTags(activeQuery || undefined, signal),
    [activeQuery],
    { cacheKey, enabled },
  )

  return {
    suggestions: data?.items?.map((tag) => tag.name) ?? [],
    error,
    loading,
    reload,
  }
}
