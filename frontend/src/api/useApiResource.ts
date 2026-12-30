import { useCallback, useEffect, useState, type DependencyList } from 'react'
import { asApiError } from './asApiError'
import type { ApiError } from './client'

interface ApiResourceState<T> {
  data: T | undefined
  error: ApiError | undefined
  loading: boolean
}

const initialState = { data: undefined, error: undefined, loading: true }

/**
 * Loads data with fetcher. A change of deps discards the old data; reload()
 * keeps it on screen while fetching again. A 401 needs no handling here: the
 * client attempts a refresh and notifies AuthProvider when unauthenticated.
 */
export function useApiResource<T>(
  fetcher: (signal: AbortSignal) => Promise<T>,
  deps: DependencyList,
): ApiResourceState<T> & { reload: () => void } {
  const [state, setState] = useState<ApiResourceState<T>>(initialState)
  const [attempt, setAttempt] = useState(0)

  // Resetting in the cleanup avoids a synchronous setState in an effect body.
  useEffect(
    () => () => setState(initialState),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    deps,
  )

  useEffect(() => {
    const controller = new AbortController()
    fetcher(controller.signal)
      .then((data) => {
        if (controller.signal.aborted) return
        setState({ data, error: undefined, loading: false })
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return
        setState((previous) => ({ data: previous.data, error: asApiError(error), loading: false }))
      })
    return () => controller.abort()
    // The caller recreates fetcher whenever deps change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, attempt])

  const reload = useCallback(() => {
    setState((previous) => ({ ...previous, error: undefined, loading: true }))
    setAttempt((n) => n + 1)
  }, [])

  return { ...state, reload }
}
