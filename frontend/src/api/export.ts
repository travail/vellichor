import { ApiError, apiRequest } from './client'

export type ExportFormat = 'html' | 'json' | 'csv'

/** All bookmarks of the signed-in user in the requested export format. */
export async function exportBookmarks(format: ExportFormat = 'html'): Promise<Blob> {
  const path = format === 'html' ? '/bookmarks/export' : `/bookmarks/export?format=${format}`
  const response = await apiRequest(path)
  try {
    return await response.blob()
  } catch (error) {
    // The connection can drop after the headers have arrived.
    throw new ApiError(0, 'Cannot read the response', { cause: error })
  }
}
