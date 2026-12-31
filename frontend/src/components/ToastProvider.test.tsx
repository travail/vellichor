import { act, fireEvent, render, screen } from '@testing-library/react'
import { useRef } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useToast } from './toast-context'
import { ToastProvider } from './ToastProvider'

function Trigger() {
  const { showToast, dismissToast } = useToast()
  const firstIdRef = useRef<number | undefined>(undefined)
  return (
    <div>
      <button
        type="button"
        onClick={() => {
          firstIdRef.current = showToast('First saved.')
        }}
      >
        First
      </button>
      <button type="button" onClick={() => showToast('Second updated.')}>
        Second
      </button>
      <button type="button" onClick={() => showToast('Failed.', 'error')}>
        Error
      </button>
      <button type="button" onClick={() => dismissToast(firstIdRef.current)}>
        Dismiss first
      </button>
    </div>
  )
}

describe('ToastProvider', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('shows a toast, replaces it on consecutive calls, and auto-dismisses', () => {
    vi.useFakeTimers()
    render(
      <ToastProvider>
        <Trigger />
      </ToastProvider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'First' }))
    expect(screen.getByRole('status')).toHaveTextContent('First saved.')

    fireEvent.click(screen.getByRole('button', { name: 'Second' }))
    expect(screen.getByRole('status')).toHaveTextContent('Second updated.')

    act(() => {
      vi.advanceTimersByTime(4000)
    })
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('dismisses manually and clears its timer on unmount', () => {
    vi.useFakeTimers()
    const { unmount } = render(
      <ToastProvider>
        <Trigger />
      </ToastProvider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'First' }))
    expect(screen.getByRole('status')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(screen.queryByRole('status')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'First' }))
    unmount()
    act(() => {
      vi.advanceTimersByTime(4000)
    })
  })

  it('persists error toasts and ignores stale dismissToast calls', () => {
    vi.useFakeTimers()
    render(
      <ToastProvider>
        <Trigger />
      </ToastProvider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'First' }))
    fireEvent.click(screen.getByRole('button', { name: 'Error' }))

    act(() => {
      vi.advanceTimersByTime(10_000)
    })
    expect(screen.getByRole('alert')).toHaveTextContent('Failed.')

    fireEvent.click(screen.getByRole('button', { name: 'Dismiss first' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Failed.')
  })
})
