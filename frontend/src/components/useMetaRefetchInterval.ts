import { useCallback, useEffect, useRef } from 'react'
import type { Query } from '@tanstack/react-query'

export const META_POLL_INTERVAL_MS = 3_000
export const META_POLL_MAX_ATTEMPTS = 10

interface UseMetaRefetchIntervalOptions<TData> {
  /** Predicate returning true while metadata is still pending. */
  isPending: (data: TData | undefined) => boolean
  /** Resets the retry counter when this value changes (e.g. bookmark id or list query key). */
  resetKey: string
}

/**
 * Returns a TanStack Query `refetchInterval` callback that polls at a fixed
 * interval while `isPending(data)` is true, stopping after a maximum number of
 * attempts or on error.
 *
 * Counts attempts by observing advances of `query.state.dataUpdateCount` so
 * repeated callback evaluations (re-renders, StrictMode) do not consume quota.
 */
export function useMetaRefetchInterval<TData>({
  isPending,
  resetKey,
}: UseMetaRefetchIntervalOptions<TData>): {
  refetchInterval: (query: Query<TData, Error, TData, readonly unknown[]>) => number | false
  reset: () => void
} {
  const pollCountRef = useRef(0)
  const lastDataUpdateCountRef = useRef<number | null>(null)
  const isPendingRef = useRef(isPending)

  useEffect(() => {
    isPendingRef.current = isPending
  }, [isPending])

  const reset = useCallback(() => {
    pollCountRef.current = 0
    lastDataUpdateCountRef.current = null
  }, [])

  useEffect(() => {
    pollCountRef.current = 0
    lastDataUpdateCountRef.current = null
  }, [resetKey])

  const refetchInterval = useCallback(
    (query: Query<TData, Error, TData, readonly unknown[]>): number | false => {
      if (query.state.status === 'error' || !isPendingRef.current(query.state.data)) {
        pollCountRef.current = 0
        lastDataUpdateCountRef.current = null
        return false
      }

      const updateCount = query.state.dataUpdateCount
      if (lastDataUpdateCountRef.current === null) {
        lastDataUpdateCountRef.current = updateCount
      } else if (updateCount !== lastDataUpdateCountRef.current) {
        pollCountRef.current += 1
        lastDataUpdateCountRef.current = updateCount
      }

      if (pollCountRef.current >= META_POLL_MAX_ATTEMPTS) return false
      return META_POLL_INTERVAL_MS
    },
    [],
  )

  return { refetchInterval, reset }
}
