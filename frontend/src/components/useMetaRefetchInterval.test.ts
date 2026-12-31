import { act, renderHook } from '@testing-library/react'
import type { Query } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import {
  META_POLL_INTERVAL_MS,
  META_POLL_MAX_ATTEMPTS,
  useMetaRefetchInterval,
} from './useMetaRefetchInterval'

interface Sample {
  pending: boolean
}

function makeQuery(
  data: Sample | undefined,
  dataUpdateCount: number,
  status: 'pending' | 'success' | 'error' = 'success',
): Query<Sample, Error, Sample, readonly unknown[]> {
  return { state: { data, dataUpdateCount, status } } as Query<Sample, Error, Sample, readonly unknown[]>
}

describe('useMetaRefetchInterval', () => {
  it('polls up to the max attempt limit based on dataUpdateCount advances', () => {
    const { result } = renderHook(() =>
      useMetaRefetchInterval<Sample>({
        isPending: (data) => Boolean(data?.pending),
        resetKey: 'k1',
      }),
    )

    // Initial fetch (count 1) schedules poll #1.
    expect(result.current.refetchInterval(makeQuery({ pending: true }, 1))).toBe(META_POLL_INTERVAL_MS)
    // Repeated evaluations with the same dataUpdateCount do not consume quota.
    expect(result.current.refetchInterval(makeQuery({ pending: true }, 1))).toBe(META_POLL_INTERVAL_MS)

    for (let poll = 1; poll < META_POLL_MAX_ATTEMPTS; poll += 1) {
      expect(result.current.refetchInterval(makeQuery({ pending: true }, poll + 1))).toBe(META_POLL_INTERVAL_MS)
    }

    // After poll #10 completes (initial + 10 = 11), polling stops.
    expect(result.current.refetchInterval(makeQuery({ pending: true }, META_POLL_MAX_ATTEMPTS + 1))).toBe(false)
  })

  it('stops and resets on error or when pending becomes false', () => {
    const { result } = renderHook(() =>
      useMetaRefetchInterval<Sample>({
        isPending: (data) => Boolean(data?.pending),
        resetKey: 'k1',
      }),
    )

    expect(result.current.refetchInterval(makeQuery({ pending: true }, 1))).toBe(META_POLL_INTERVAL_MS)
    expect(result.current.refetchInterval(makeQuery({ pending: true }, 2, 'error'))).toBe(false)

    // After recovery, the quota starts fresh from the new baseline.
    expect(result.current.refetchInterval(makeQuery({ pending: true }, 3))).toBe(META_POLL_INTERVAL_MS)
    expect(result.current.refetchInterval(makeQuery({ pending: false }, 4))).toBe(false)
  })

  it('resets when resetKey changes or reset() is called', () => {
    const { result, rerender } = renderHook(
      ({ resetKey }) =>
        useMetaRefetchInterval<Sample>({
          isPending: (data) => Boolean(data?.pending),
          resetKey,
        }),
      { initialProps: { resetKey: 'page-1' } },
    )

    for (let update = 1; update <= META_POLL_MAX_ATTEMPTS + 1; update += 1) {
      result.current.refetchInterval(makeQuery({ pending: true }, update))
    }
    expect(result.current.refetchInterval(makeQuery({ pending: true }, META_POLL_MAX_ATTEMPTS + 1))).toBe(false)

    rerender({ resetKey: 'page-2' })
    expect(result.current.refetchInterval(makeQuery({ pending: true }, META_POLL_MAX_ATTEMPTS + 1))).toBe(
      META_POLL_INTERVAL_MS,
    )

    for (let update = META_POLL_MAX_ATTEMPTS + 2; update <= META_POLL_MAX_ATTEMPTS * 2 + 1; update += 1) {
      result.current.refetchInterval(makeQuery({ pending: true }, update))
    }
    expect(result.current.refetchInterval(makeQuery({ pending: true }, META_POLL_MAX_ATTEMPTS * 2 + 1))).toBe(false)

    act(() => result.current.reset())
    expect(result.current.refetchInterval(makeQuery({ pending: true }, META_POLL_MAX_ATTEMPTS * 2 + 2))).toBe(
      META_POLL_INTERVAL_MS,
    )
  })
})
