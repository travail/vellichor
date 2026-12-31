import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import * as exportApi from '../api/export'
import * as importApi from '../api/import'
import * as queryKeys from '../api/queryKeys'
import * as downloadLib from '../lib/download'
import { BookmarkDataSection } from './BookmarkDataSection'

function renderSection() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <BookmarkDataSection />
    </QueryClientProvider>,
  )
  return { client }
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('BookmarkDataSection', () => {
  it('exports html, json, and csv formats', async () => {
    const exportSpy = vi.spyOn(exportApi, 'exportBookmarks').mockResolvedValue(new Blob(['data']))
    const saveSpy = vi.spyOn(downloadLib, 'saveBlob').mockImplementation(() => {})

    renderSection()

    fireEvent.click(screen.getByRole('button', { name: 'Export HTML' }))
    await waitFor(() => expect(exportSpy).toHaveBeenCalledWith('html'))

    fireEvent.click(screen.getByRole('button', { name: 'Export JSON' }))
    await waitFor(() => expect(exportSpy).toHaveBeenCalledWith('json'))

    fireEvent.click(screen.getByRole('button', { name: 'Export CSV' }))
    await waitFor(() => expect(exportSpy).toHaveBeenCalledWith('csv'))

    expect(saveSpy).toHaveBeenCalledTimes(3)
  })

  it('imports a file with merge strategy, renders summary and errors, and invalidates queries', async () => {
    const importSpy = vi.spyOn(importApi, 'importBookmarks').mockResolvedValue({
      total: 3,
      created: 1,
      merged: 1,
      skipped: 0,
      failed: 1,
      errors: [{ index: 2, url: 'javascript:void(0)', reason: 'invalid scheme' }],
    })
    const invalidateSpy = vi.spyOn(queryKeys, 'invalidateBookmarksQueries').mockResolvedValue()

    const { client } = renderSection()
    const clientInvalidateSpy = vi.spyOn(client, 'invalidateQueries').mockResolvedValue()

    const file = new File(['<DL></DL>'], 'bookmarks.html', { type: 'text/html' })
    const input = screen.getByLabelText('Bookmark file (HTML or JSON)')
    fireEvent.change(input, { target: { files: [file] } })
    fireEvent.click(screen.getByRole('radio', { name: 'Merge with existing' }))
    fireEvent.click(screen.getByRole('button', { name: 'Import' }))

    await waitFor(() => expect(importSpy).toHaveBeenCalledWith(file, { onDuplicate: 'merge' }))
    expect(await screen.findByText('Import complete')).toBeInTheDocument()
    expect(screen.getByText('javascript:void(0)')).toBeInTheDocument()
    expect(screen.getByText('invalid scheme')).toBeInTheDocument()
    expect(invalidateSpy).toHaveBeenCalledWith(client)
    expect(clientInvalidateSpy).toHaveBeenCalledWith({ queryKey: queryKeys.bookmarkKeys.all })
  })
})
