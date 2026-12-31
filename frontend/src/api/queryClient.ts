import { QueryClient } from '@tanstack/react-query'

export const DEFAULT_STALE_TIME_MS = 30_000
export const DEFAULT_GC_TIME_MS = 5 * 60_000

/**
 * Creates a QueryClient configured with the app's caching and retry defaults.
 * Auto-retry is disabled so single failures surface immediately and rely on
 * explicit user Retry actions.
 */
export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: DEFAULT_STALE_TIME_MS,
        gcTime: DEFAULT_GC_TIME_MS,
        retry: false,
      },
    },
  })
}

export const queryClient = createQueryClient()
