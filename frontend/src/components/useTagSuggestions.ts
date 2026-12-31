import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { asApiError } from '../api/asApiError'
import { tagKeys } from '../api/queryKeys'
import { listTags } from '../api/tags'

const TAG_DEBOUNCE_MS = 200

/**
 * Fetches tag suggestions matching the prefix query via GET /tags?q= with
 * debouncing and TanStack Query caching. Only fetches while enabled is true.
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
  const { data, error, isLoading, refetch } = useQuery({
    queryKey: tagKeys.list(activeQuery),
    queryFn: ({ signal }) => listTags(activeQuery || undefined, signal),
    enabled,
  })

  return {
    suggestions: data?.items?.map((tag) => tag.name) ?? [],
    error: error ? asApiError(error) : undefined,
    loading: isLoading,
    reload: () => {
      void refetch()
    },
  }
}
