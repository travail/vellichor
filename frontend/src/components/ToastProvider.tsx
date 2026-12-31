import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { ToastContext, type ShowToastOptions, type ToastAction, type ToastVariant } from './toast-context'

const AUTO_DISMISS_MS = 4000

interface ToastState {
  id: number
  message: string
  variant: ToastVariant
  action?: ToastAction
}

const variantClasses: Record<ToastVariant, string> = {
  success: 'border-success-line bg-success-surface text-success-text',
  error: 'border-danger-line bg-danger-surface text-danger-text',
  info: 'border-line bg-surface text-ink',
}

/**
 * Provides transient completion/status feedback above routes so messages
 * remain visible across navigation. Consecutive toasts replace the previous one.
 */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [toast, setToast] = useState<ToastState | null>(null)
  const nextIdRef = useRef(0)
  const activeIdRef = useRef<number | null>(null)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      clearTimeout(timerRef.current)
      timerRef.current = null
    }
  }, [])

  const dismissToast = useCallback(
    (id?: number) => {
      if (id !== undefined && activeIdRef.current !== id) return
      clearTimer()
      activeIdRef.current = null
      setToast(null)
    },
    [clearTimer],
  )

  const showToast = useCallback(
    (message: string, variant: ToastVariant = 'success', options?: ShowToastOptions): number => {
      clearTimer()
      nextIdRef.current += 1
      const id = nextIdRef.current
      const persist = options?.persist ?? variant === 'error'
      activeIdRef.current = id
      setToast({ id, message, variant, action: options?.action })
      if (!persist) {
        timerRef.current = setTimeout(() => {
          timerRef.current = null
          activeIdRef.current = null
          setToast(null)
        }, AUTO_DISMISS_MS)
      }
      return id
    },
    [clearTimer],
  )

  useEffect(() => clearTimer, [clearTimer])

  const isError = toast?.variant === 'error'

  return (
    <ToastContext.Provider value={{ showToast, dismissToast }}>
      {children}
      {toast && (
        <div
          role={isError ? 'alert' : 'status'}
          aria-live={isError ? 'assertive' : 'polite'}
          data-toast-id={toast.id}
          className={`fixed right-4 bottom-4 z-50 flex max-w-md items-center gap-3 rounded border px-4 py-2 text-sm shadow ${variantClasses[toast.variant]}`}
        >
          <span>{toast.message}</span>
          {toast.action && (
            <button
              type="button"
              onClick={() => {
                const action = toast.action
                dismissToast(toast.id)
                action?.onClick()
              }}
              className="shrink-0 rounded border border-line-strong bg-surface px-2.5 py-1 text-xs text-ink hover:bg-surface-subtle"
            >
              {toast.action.label}
            </button>
          )}
          <button
            type="button"
            aria-label="Dismiss"
            onClick={() => dismissToast(toast.id)}
            className="shrink-0 rounded px-1.5 py-0.5 text-xs hover:bg-black/10 dark:hover:bg-white/10"
          >
            ×
          </button>
        </div>
      )}
    </ToastContext.Provider>
  )
}
