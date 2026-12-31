import { createContext, useContext } from 'react'

export type ToastVariant = 'success' | 'error' | 'info'

export interface ToastAction {
  label: string
  onClick: () => void
}

export interface ShowToastOptions {
  action?: ToastAction
  persist?: boolean
}

export interface ToastContextValue {
  showToast: (message: string, variant?: ToastVariant, options?: ShowToastOptions) => number
  dismissToast: (id?: number) => void
}

// Default to a no-op so route tests that do not mount ToastProvider keep working.
export const ToastContext = createContext<ToastContextValue>({
  showToast: () => 0,
  dismissToast: () => {},
})

export function useToast(): ToastContextValue {
  return useContext(ToastContext)
}
