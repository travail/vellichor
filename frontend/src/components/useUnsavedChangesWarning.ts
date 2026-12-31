import { useCallback, useEffect, useRef } from 'react'
import { useBlocker } from 'react-router'

const CONFIRM_MESSAGE = 'You have unsaved changes. Leave this page?'

/**
 * Warns before leaving a page with unsaved form edits, covering both
 * in-app navigation (React Router useBlocker) and browser unload events.
 * Call allowNavigation() before programmatic navigation after save/delete.
 */
export function useUnsavedChangesWarning(isDirty: boolean) {
  const isDirtyRef = useRef(isDirty)
  const allowRef = useRef(false)

  useEffect(() => {
    isDirtyRef.current = isDirty
  }, [isDirty])

  const blocker = useBlocker(() => isDirtyRef.current && !allowRef.current)

  const allowNavigation = useCallback(() => {
    allowRef.current = true
  }, [])

  useEffect(() => {
    if (!isDirty) return
    const handleBeforeUnload = (event: BeforeUnloadEvent) => {
      if (!allowRef.current) event.preventDefault()
    }
    window.addEventListener('beforeunload', handleBeforeUnload)
    return () => window.removeEventListener('beforeunload', handleBeforeUnload)
  }, [isDirty])

  useEffect(() => {
    if (blocker.state !== 'blocked') return
    if (window.confirm(CONFIRM_MESSAGE)) {
      blocker.proceed()
    } else {
      blocker.reset()
    }
  }, [blocker])

  return { allowNavigation }
}
