import { useCallback, useEffect, useRef } from 'react'

/**
 * For work that finishes after a request: whether the page that started it is
 * still the one on screen, so that a late answer does not move the user.
 */
export function useIsMounted(): () => boolean {
  const mounted = useRef(false)

  useEffect(() => {
    // Set here, not in useRef, because StrictMode runs the cleanup once.
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  return useCallback(() => mounted.current, [])
}
