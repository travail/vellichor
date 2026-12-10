import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ApiError } from './client'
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
})
