import { useCallback, useEffect, useRef, useState, type DependencyList } from 'react'
import { asApiError } from './asApiError'
import { getSessionEpoch, type ApiError } from './client'
import { getCachedResource, isCacheFresh, setCachedResource } from './resourceCache'

const DEFAULT_STALE_TIME_MS = 30_000

export interface UseApiResourceOptions {
  /** Cache key for in-memory stale-while-revalidate caching. Omit to disable caching. */
  cacheKey?: string
  /** Duration in milliseconds before cached data is revalidated in the background. */
  staleTimeMs?: number
  /** When false, the fetcher is not called and loading is false. Defaults to true. */
  enabled?: boolean
}

interface ApiResourceState<T> {
  cacheKey?: string
  data: T | undefined
  error: ApiError | undefined
  loading: boolean
}

interface FetchAttempt {
  count: number
  silent: boolean
}

const initialState: ApiResourceState<never> = { data: undefined, error: undefined, loading: true }

/**
 * Loads data with fetcher. When cacheKey is given, cached data is shown
 * immediately while stale or invalidated entries revalidate in the background.
 * Without cacheKey, a change of deps discards the old data. reload() keeps
 * existing data on screen while fetching again. silentReload() revalidates
 * without setting loading to true or overwriting existing data on error.
 * A 401 needs no handling here: the client attempts a refresh and notifies
 * AuthProvider when unauthenticated.
 */
export function useApiResource<T>(
  fetcher: (signal: AbortSignal) => Promise<T>,
  deps: DependencyList,
  options?: UseApiResourceOptions,
): {
  data: T | undefined
  error: ApiError | undefined
  loading: boolean
  reload: () => void
  silentReload: () => void
  setData: (data: T) => void
} {
  const cacheKey = options?.cacheKey
  const staleTimeMs = options?.staleTimeMs ?? DEFAULT_STALE_TIME_MS
  const enabled = options?.enabled ?? true

  const [state, setState] = useState<ApiResourceState<T>>(initialState)
  const [attempt, setAttempt] = useState<FetchAttempt>({ count: 0, silent: false })
  const lastAttemptRef = useRef(0)

  const cached = cacheKey !== undefined ? getCachedResource<T>(cacheKey) : undefined

  // Resetting in the cleanup avoids a synchronous setState in an effect body.
  useEffect(
    () => () => {
      if (cacheKey === undefined) setState(initialState)
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [...deps, cacheKey],
  )

  useEffect(() => {
    if (!enabled) return

    const forced = attempt.count !== lastAttemptRef.current
    const isSilent = forced && attempt.silent

    if (!forced && cacheKey !== undefined) {
      const entry = getCachedResource<T>(cacheKey)
      if (entry !== undefined && isCacheFresh(entry, staleTimeMs)) {
        return
      }
    }

    const controller = new AbortController()
    const startedEpoch = getSessionEpoch()

    fetcher(controller.signal)
      .then((data) => {
        if (controller.signal.aborted) return
        if (cacheKey !== undefined && getSessionEpoch() !== startedEpoch) return
        lastAttemptRef.current = attempt.count
        if (cacheKey !== undefined) {
          setCachedResource(cacheKey, data)
        }
        setState({ cacheKey, data, error: undefined, loading: false })
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return
        if (cacheKey !== undefined && getSessionEpoch() !== startedEpoch) return
        lastAttemptRef.current = attempt.count
        if (isSilent) return
        const apiError = asApiError(error)
        setState((previous) => {
          const fallback =
            cacheKey !== undefined
              ? (previous.cacheKey === cacheKey ? previous.data : getCachedResource<T>(cacheKey)?.data)
              : (previous.cacheKey === undefined ? previous.data : undefined)
          return { cacheKey, data: fallback, error: apiError, loading: false }
        })
      })
    return () => controller.abort()
    // The caller recreates fetcher whenever deps change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, cacheKey, staleTimeMs, enabled, attempt])

  const reload = useCallback(() => {
    setState((previous) => {
      if (cacheKey !== undefined) {
        const data = previous.cacheKey === cacheKey ? previous.data : getCachedResource<T>(cacheKey)?.data
        return { cacheKey, data, error: undefined, loading: true }
      }
      return { ...previous, error: undefined, loading: true }
    })
    setAttempt((prev) => ({ count: prev.count + 1, silent: false }))
  }, [cacheKey])

  const silentReload = useCallback(() => {
    setAttempt((prev) => ({ count: prev.count + 1, silent: true }))
  }, [])

  const setData = useCallback(
    (data: T) => {
      if (cacheKey !== undefined) {
        setCachedResource(cacheKey, data)
      }
      setState({ cacheKey, data, error: undefined, loading: false })
    },
    [cacheKey],
  )

  if (!enabled) {
    if (cacheKey !== undefined) {
      const data = state.cacheKey === cacheKey ? state.data : cached?.data
      const error = state.cacheKey === cacheKey ? state.error : undefined
      return { data, error, loading: false, reload, silentReload, setData }
    }
    return { data: undefined, error: undefined, loading: false, reload, silentReload, setData }
  }

  if (cacheKey !== undefined) {
    if (state.cacheKey === cacheKey) {
      return { data: state.data, error: state.error, loading: state.loading, reload, silentReload, setData }
    }
    if (cached !== undefined) {
      return { data: cached.data, error: undefined, loading: false, reload, silentReload, setData }
    }
    return { data: undefined, error: undefined, loading: true, reload, silentReload, setData }
  }

  if (state.cacheKey !== undefined) {
    return { data: undefined, error: undefined, loading: true, reload, silentReload, setData }
  }

  return { data: state.data, error: state.error, loading: state.loading, reload, silentReload, setData }
}
