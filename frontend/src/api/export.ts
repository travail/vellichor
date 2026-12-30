import { ApiError, apiRequest } from './client'

/** All bookmarks of the signed-in user as a Netscape bookmark HTML file. */
export async function exportBookmarks(): Promise<Blob> {
  const response = await apiRequest('/bookmarks/export')
  try {
    return await response.blob()
  } catch (error) {
    // The connection can drop after the headers have arrived.
    throw new ApiError(0, 'Cannot read the response', { cause: error })
  }
}
