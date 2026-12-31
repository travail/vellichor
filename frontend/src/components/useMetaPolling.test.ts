import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { META_POLL_INTERVAL_MS, META_POLL_MAX_ATTEMPTS, useMetaPolling } from './useMetaPolling'

describe('useMetaPolling', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('polls at the fixed interval while pending and stops at the max attempt limit', async () => {
    vi.useFakeTimers()
    const silentReload = vi.fn()
    let data = { v: 0 }

    const { rerender } = renderHook(
      ({ data: currentData }) => useMetaPolling({ pending: true, data: currentData, silentReload, resetKey: 'k1' }),
      { initialProps: { data } },
    )

    for (let attempt = 1; attempt <= META_POLL_MAX_ATTEMPTS; attempt += 1) {
      await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS))
      expect(silentReload).toHaveBeenCalledTimes(attempt)
      data = { v: attempt }
      rerender({ data })
    }

    await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS * 2))
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS)
  })

  it('resets attempts when resetKey changes and resumes polling', async () => {
    vi.useFakeTimers()
    const silentReload = vi.fn()
    let data = { v: 0 }

    const { rerender } = renderHook(
      ({ data: currentData, resetKey }) =>
        useMetaPolling({ pending: true, data: currentData, silentReload, resetKey }),
      { initialProps: { data, resetKey: 'page-1' } },
    )

    for (let attempt = 1; attempt <= META_POLL_MAX_ATTEMPTS; attempt += 1) {
      await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS))
      data = { v: attempt }
      rerender({ data, resetKey: 'page-1' })
    }
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS)

    await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS))
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS)

    // Changing resetKey resets the counter even if data reference stays the same.
    rerender({ data, resetKey: 'page-2' })
    await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS))
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS + 1)
  })

  it('resets attempts when reset() is called', async () => {
    vi.useFakeTimers()
    const silentReload = vi.fn()
    let data = { v: 0 }

    const { result, rerender } = renderHook(
      ({ data: currentData }) => useMetaPolling({ pending: true, data: currentData, silentReload, resetKey: 'id-1' }),
      { initialProps: { data } },
    )

    for (let attempt = 1; attempt <= META_POLL_MAX_ATTEMPTS; attempt += 1) {
      await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS))
      data = { v: attempt }
      rerender({ data })
    }
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS)

    act(() => result.current.reset())
    data = { v: META_POLL_MAX_ATTEMPTS + 1 }
    rerender({ data })
    await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS))
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS + 1)
  })

  it('stops polling and resets when pending becomes false', async () => {
    vi.useFakeTimers()
    const silentReload = vi.fn()
    let data = { v: 0 }

    const { rerender } = renderHook(
      ({ pending, data: currentData }) => useMetaPolling({ pending, data: currentData, silentReload, resetKey: 'k1' }),
      { initialProps: { pending: true, data } },
    )

    for (let attempt = 1; attempt <= META_POLL_MAX_ATTEMPTS; attempt += 1) {
      await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS))
      data = { v: attempt }
      rerender({ pending: true, data })
    }
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS)

    rerender({ pending: false, data })
    await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS * 2))
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS)

    rerender({ pending: true, data })
    await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS))
    expect(silentReload).toHaveBeenCalledTimes(META_POLL_MAX_ATTEMPTS + 1)
  })

  it('clears the pending timer on unmount', async () => {
    vi.useFakeTimers()
    const silentReload = vi.fn()

    const { unmount } = renderHook(() =>
      useMetaPolling({ pending: true, data: { v: 0 }, silentReload, resetKey: 'k1' }),
    )

    unmount()
    await act(() => vi.advanceTimersByTimeAsync(META_POLL_INTERVAL_MS * 2))
    expect(silentReload).not.toHaveBeenCalled()
  })
})
