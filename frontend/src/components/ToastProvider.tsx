import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { ToastContext, type ToastVariant } from './toast-context'

const AUTO_DISMISS_MS = 4000

interface ToastState {
  id: number
  message: string
  variant: ToastVariant
}

const variantClasses: Record<ToastVariant, string> = {
  success: 'border-green-200 bg-green-50 text-green-900',
  error: 'border-red-200 bg-red-50 text-red-900',
  info: 'border-gray-200 bg-white text-gray-900',
}

/**
 * Provides transient completion/status feedback above routes so messages
 * remain visible across navigation. Consecutive toasts replace the previous one.
 */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [toast, setToast] = useState<ToastState | null>(null)
  const nextIdRef = useRef(0)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      clearTimeout(timerRef.current)
      timerRef.current = null
    }
  }, [])

  const dismiss = useCallback(() => {
    clearTimer()
    setToast(null)
  }, [clearTimer])

  const showToast = useCallback(
    (message: string, variant: ToastVariant = 'success') => {
      clearTimer()
      nextIdRef.current += 1
      setToast({ id: nextIdRef.current, message, variant })
      timerRef.current = setTimeout(() => {
        timerRef.current = null
        setToast(null)
      }, AUTO_DISMISS_MS)
    },
    [clearTimer],
  )

  useEffect(() => clearTimer, [clearTimer])

  return (
    <ToastContext.Provider value={{ showToast }}>
      {children}
      {toast && (
        <div
          role="status"
          aria-live="polite"
          data-toast-id={toast.id}
          className={`fixed right-4 bottom-4 z-50 flex items-center gap-3 rounded border px-4 py-2 text-sm shadow ${variantClasses[toast.variant]}`}
        >
          <span>{toast.message}</span>
          <button
            type="button"
            aria-label="Dismiss"
            onClick={dismiss}
            className="rounded px-1.5 py-0.5 text-xs hover:bg-black/5"
          >
            ×
          </button>
        </div>
      )}
    </ToastContext.Provider>
  )
}
