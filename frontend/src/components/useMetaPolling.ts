import { useCallback, useEffect, useRef } from 'react'

export const META_POLL_INTERVAL_MS = 3_000
export const META_POLL_MAX_ATTEMPTS = 10

interface UseMetaPollingOptions {
  /** Whether there is currently pending metadata to poll for. */
  pending: boolean
  /** Latest data reference; polling re-arms whenever a new response arrives. */
  data: unknown
  /** Triggers a background reload without showing loading/error UI. */
  silentReload: () => void
  /** Resets the retry counter when this value changes (e.g. bookmark id or list query key). */
  resetKey: string
}

/**
 * Polls for metadata completion at a fixed interval up to a maximum number of
 * attempts. Returns a `reset` callback for manual refreshes.
 *
 * `reset()` only clears the attempt counter; polling re-arms when `data`
 * changes or `pending` becomes `true`.
 *
 * Note: silentReload swallows transient errors without changing `data`, so
 * polling intentionally stops after a failed poll until the next load or reset.
 */
export function useMetaPolling({ pending, data, silentReload, resetKey }: UseMetaPollingOptions): {
  reset: () => void
} {
  const pollCountRef = useRef(0)

  const reset = useCallback(() => {
    pollCountRef.current = 0
  }, [])

  useEffect(() => {
    pollCountRef.current = 0
  }, [resetKey])

  useEffect(() => {
    if (!pending) {
      pollCountRef.current = 0
      return
    }
    if (pollCountRef.current >= META_POLL_MAX_ATTEMPTS) return
    const timer = window.setTimeout(() => {
      pollCountRef.current += 1
      silentReload()
    }, META_POLL_INTERVAL_MS)
    return () => window.clearTimeout(timer)
  }, [pending, data, silentReload, resetKey])

  return { reset }
}
