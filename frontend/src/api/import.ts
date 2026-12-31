import type { components } from '../types/api'
import { apiFetch } from './client'

export type ImportFormat = 'auto' | 'html' | 'json'
export type DuplicateStrategy = 'skip' | 'merge'
export type BookmarkImportResult = components['schemas']['BookmarkImportResult']
export type BookmarkImportError = components['schemas']['BookmarkImportError']

export interface ImportBookmarksOptions {
  format?: ImportFormat
  onDuplicate: DuplicateStrategy
}

/** Imports bookmarks from a Netscape HTML or vellichor JSON export file. */
export function importBookmarks(
  file: File,
  options: ImportBookmarksOptions,
): Promise<BookmarkImportResult> {
  const form = new FormData()
  form.append('file', file)
  if (options.format && options.format !== 'auto') {
    form.append('format', options.format)
  }
  form.append('onDuplicate', options.onDuplicate)
  return apiFetch<BookmarkImportResult>('/bookmarks/import', {
    method: 'POST',
    body: form,
  })
}
