import { createContext, useContext } from 'react'

export type ToastVariant = 'success' | 'error' | 'info'

export interface ToastContextValue {
  showToast: (message: string, variant?: ToastVariant) => void
}

// Default to a no-op so route tests that do not mount ToastProvider keep working.
export const ToastContext = createContext<ToastContextValue>({
  showToast: () => {},
})

export function useToast(): ToastContextValue {
  return useContext(ToastContext)
}
