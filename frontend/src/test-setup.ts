import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, vi } from 'vitest'
import { clearResourceCache } from './api/resourceCache'

// Vitest runs without `globals`, so Testing Library cannot register its own
// cleanup and rendered DOM would leak between tests.
afterEach(() => {
  cleanup()
  clearResourceCache()
  localStorage.clear()
  sessionStorage.clear()
  vi.unstubAllGlobals()
})
