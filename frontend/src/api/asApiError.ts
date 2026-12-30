import { ApiError } from './client'

/** For catch blocks: anything that is not an ApiError is an unreadable response. */
export function asApiError(error: unknown): ApiError {
  return error instanceof ApiError ? error : new ApiError(0, 'Cannot read the response', { cause: error })
}
