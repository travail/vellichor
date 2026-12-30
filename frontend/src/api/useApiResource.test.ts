import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { advanceSessionEpoch, ApiError } from './client'
import { invalidateResourceCache, setCachedResource } from './resourceCache'
import { useApiResource } from './useApiResource'

describe('useApiResource', () => {
  it('keeps the data while reloading, even when the reload fails', async () => {
    const fetcher = vi.fn().mockResolvedValueOnce('first').mockRejectedValueOnce(new ApiError(500, 'boom'))
    const { result } = renderHook(() => useApiResource(fetcher, []))
    await waitFor(() => expect(result.current.data).toBe('first'))

    act(() => result.current.reload())

    expect(result.current).toMatchObject({ data: 'first', loading: true })
    await waitFor(() => expect(result.current.error?.message).toBe('boom'))
    expect(result.current.data).toBe('first')
  })

  it('discards the data when deps change', async () => {
    const fetcher = vi.fn().mockResolvedValueOnce('a').mockReturnValue(new Promise(() => {}))
    const { result, rerender } = renderHook(({ id }) => useApiResource(fetcher, [id]), {
      initialProps: { id: 1 },
    })
    await waitFor(() => expect(result.current.data).toBe('a'))

    rerender({ id: 2 })

    expect(result.current).toMatchObject({ data: undefined, loading: true })
  })

  it('returns fresh cached data immediately without refetching', async () => {
    setCachedResource('items:1', 'cached-value')
    const fetcher = vi.fn().mockResolvedValue('fresh-value')

    const { result } = renderHook(() => useApiResource(fetcher, [1], { cacheKey: 'items:1', staleTimeMs: 30_000 }))

    expect(result.current).toMatchObject({ data: 'cached-value', error: undefined, loading: false })
    expect(fetcher).not.toHaveBeenCalled()
  })

  it('shows invalidated cached data while revalidating in the background', async () => {
    setCachedResource('items:2', 'old-value')
    invalidateResourceCache('items:')
    const fetcher = vi.fn().mockResolvedValue('new-value')

    const { result } = renderHook(() => useApiResource(fetcher, [2], { cacheKey: 'items:2', staleTimeMs: 60_000 }))

    expect(result.current).toMatchObject({ data: 'old-value', loading: false })
    await waitFor(() => expect(result.current.data).toBe('new-value'))
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it('does not fetch when enabled is false', () => {
    const fetcher = vi.fn().mockResolvedValue('value')

    const { result } = renderHook(() =>
      useApiResource(fetcher, [], { cacheKey: 'items:disabled', enabled: false }),
    )

    expect(result.current).toMatchObject({ data: undefined, error: undefined, loading: false })
    expect(fetcher).not.toHaveBeenCalled()
  })

  it('discards an in-flight response when the session epoch advances', async () => {
    let resolveFetch: (value: string) => void = () => {}
    const fetcher = vi.fn(() => new Promise<string>((resolve) => (resolveFetch = resolve)))

    const { result } = renderHook(() => useApiResource(fetcher, [], { cacheKey: 'items:epoch' }))

    advanceSessionEpoch()
    await act(async () => {
      resolveFetch('previous-user-data')
      await Promise.resolve()
    })

    expect(result.current.data).toBeUndefined()
  })

  it('discards cached data when switching from a cacheKey to undefined', async () => {
    setCachedResource('items:cached', 'old-list')
    const fetcher = vi.fn().mockRejectedValue(new ApiError(400, 'invalid'))

    const { result, rerender } = renderHook(
      ({ cacheKey }: { cacheKey?: string }) => useApiResource(fetcher, [cacheKey], { cacheKey }),
      { initialProps: { cacheKey: 'items:cached' as string | undefined } },
    )
    expect(result.current.data).toBe('old-list')

    rerender({ cacheKey: undefined })

    expect(result.current.data).toBeUndefined()
    await waitFor(() => expect(result.current.error?.message).toBe('invalid'))
    expect(result.current.data).toBeUndefined()
  })

  it('keeps reloading a fresh cached entry if the effect remounts before completion', async () => {
    setCachedResource('items:strict', 'cached')
    let callCount = 0
    const fetcher = vi.fn((signal: AbortSignal) => {
      callCount += 1
      if (callCount === 1) {
        return new Promise<string>((_, reject) => {
          signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
        })
      }
      return Promise.resolve('reloaded')
    })

    const { result, rerender } = renderHook(
      ({ dep }) => useApiResource(fetcher, [dep], { cacheKey: 'items:strict', staleTimeMs: 60_000 }),
      { initialProps: { dep: 1 } },
    )
    expect(result.current.data).toBe('cached')

    act(() => result.current.reload())
    rerender({ dep: 2 })

    await waitFor(() => expect(result.current.data).toBe('reloaded'))
    expect(callCount).toBe(2)
  })

  it('preserves the current cacheKey error when enabled becomes false', async () => {
    const fetcher = vi.fn().mockRejectedValue(new ApiError(500, 'boom'))

    const { result, rerender } = renderHook(
      ({ enabled }) => useApiResource(fetcher, [], { cacheKey: 'items:err', enabled }),
      { initialProps: { enabled: true } },
    )
    await waitFor(() => expect(result.current.error?.message).toBe('boom'))

    rerender({ enabled: false })

    expect(result.current.error?.message).toBe('boom')
    expect(result.current.loading).toBe(false)
  })
})
