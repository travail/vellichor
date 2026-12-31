import { useQueryClient } from '@tanstack/react-query'
import { useState, type ChangeEvent, type FormEvent } from 'react'
import { asApiError } from '../api/asApiError'
import { ApiError } from '../api/client'
import { exportBookmarks, type ExportFormat } from '../api/export'
import {
  importBookmarks,
  type BookmarkImportResult,
  type DuplicateStrategy,
} from '../api/import'
import { bookmarkKeys, invalidateBookmarksQueries } from '../api/queryKeys'
import { useIsMounted } from '../auth/useIsMounted'
import { exportFileName, saveBlob } from '../lib/download'
import { ErrorNotice } from './ErrorNotice'
import { primaryButtonClass, secondaryButtonClass } from './ui'

const EXPORT_FORMATS: { format: ExportFormat; label: string }[] = [
  { format: 'html', label: 'Export HTML' },
  { format: 'json', label: 'Export JSON' },
  { format: 'csv', label: 'Export CSV' },
]

export function BookmarkDataSection() {
  const queryClient = useQueryClient()
  const isMounted = useIsMounted()

  const [exportPending, setExportPending] = useState<ExportFormat>()
  const [exportError, setExportError] = useState<ApiError>()

  const [selectedFile, setSelectedFile] = useState<File | null>(null)
  const [onDuplicate, setOnDuplicate] = useState<DuplicateStrategy>('skip')
  const [importPending, setImportPending] = useState(false)
  const [importError, setImportError] = useState<ApiError>()
  const [importResult, setImportResult] = useState<BookmarkImportResult>()

  async function handleExport(format: ExportFormat) {
    setExportError(undefined)
    setExportPending(format)
    try {
      const blob = await exportBookmarks(format)
      saveBlob(blob, exportFileName(new Date(), format))
    } catch (caught) {
      if (!isMounted()) return
      setExportError(asApiError(caught))
    } finally {
      if (isMounted()) setExportPending(undefined)
    }
  }

  function handleFileChange(event: ChangeEvent<HTMLInputElement>) {
    setImportError(undefined)
    setImportResult(undefined)
    setSelectedFile(event.target.files?.[0] ?? null)
  }

  async function handleImportSubmit(event: FormEvent) {
    event.preventDefault()
    if (!selectedFile) return
    setImportError(undefined)
    setImportResult(undefined)
    setImportPending(true)
    try {
      const result = await importBookmarks(selectedFile, { onDuplicate })
      if (result.created > 0 || result.merged > 0) {
        await invalidateBookmarksQueries(queryClient)
        if (result.merged > 0) {
          await queryClient.invalidateQueries({ queryKey: bookmarkKeys.all })
        }
      }
      if (!isMounted()) return
      setImportResult(result)
    } catch (caught) {
      if (!isMounted()) return
      setImportError(asApiError(caught))
    } finally {
      if (isMounted()) setImportPending(false)
    }
  }

  return (
    <section className="space-y-6 border-t border-line pt-6" aria-labelledby="bookmark-data-heading">
      <div>
        <h2 id="bookmark-data-heading" className="text-lg font-medium">
          Data export &amp; import
        </h2>
        <p className="mt-1 text-sm text-ink-muted">
          Export your bookmarks for backup or migration, or import a Netscape HTML or vellichor JSON export file.
        </p>
      </div>

      <div className="space-y-3">
        <h3 className="text-sm font-medium">Export</h3>
        {exportError && <ErrorNotice error={exportError} />}
        <div className="flex flex-wrap gap-2">
          {EXPORT_FORMATS.map(({ format, label }) => (
            <button
              key={format}
              type="button"
              disabled={exportPending !== undefined}
              onClick={() => void handleExport(format)}
              className={secondaryButtonClass}
            >
              {exportPending === format ? 'Exporting…' : label}
            </button>
          ))}
        </div>
        <p className="text-xs text-ink-muted">
          JSON includes all user-editable fields for backup. CSV uses standard RFC 4180 quoting; values starting with =, +, -, or @ may be interpreted as formulas by spreadsheet apps.
        </p>
      </div>

      <div className="space-y-3">
        <h3 className="text-sm font-medium">Import</h3>
        {importError && <ErrorNotice error={importError} />}
        <form className="max-w-md space-y-3" onSubmit={(event) => void handleImportSubmit(event)}>
          <div>
            <label htmlFor="import-file" className="block text-sm">
              Bookmark file (HTML or JSON)
            </label>
            <input
              id="import-file"
              type="file"
              accept=".html,.htm,.json,text/html,application/json"
              onChange={handleFileChange}
              className="mt-1 block w-full text-sm text-ink file:mr-3 file:rounded file:border file:border-line-strong file:bg-surface file:px-3 file:py-1 file:text-sm file:text-ink hover:file:bg-surface-subtle"
            />
          </div>

          <fieldset className="space-y-1">
            <legend className="text-sm">When a URL already exists</legend>
            <label className="flex items-center gap-2 text-sm">
              <input
                type="radio"
                name="onDuplicate"
                value="skip"
                checked={onDuplicate === 'skip'}
                onChange={() => setOnDuplicate('skip')}
              />
              Skip duplicates
            </label>
            <label className="flex items-center gap-2 text-sm">
              <input
                type="radio"
                name="onDuplicate"
                value="merge"
                checked={onDuplicate === 'merge'}
                onChange={() => setOnDuplicate('merge')}
              />
              Merge with existing
            </label>
          </fieldset>

          <button
            type="submit"
            disabled={!selectedFile || importPending}
            className={primaryButtonClass}
          >
            {importPending ? 'Importing…' : 'Import'}
          </button>
        </form>

        {importResult && (
          <div className="rounded border border-line p-4 text-sm" role="status">
            <p className="font-medium">Import complete</p>
            <dl className="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-5">
              <div>
                <dt className="text-ink-muted">Total</dt>
                <dd>{importResult.total}</dd>
              </div>
              <div>
                <dt className="text-ink-muted">Created</dt>
                <dd>{importResult.created}</dd>
              </div>
              <div>
                <dt className="text-ink-muted">Merged</dt>
                <dd>{importResult.merged}</dd>
              </div>
              <div>
                <dt className="text-ink-muted">Skipped</dt>
                <dd>{importResult.skipped}</dd>
              </div>
              <div>
                <dt className="text-ink-muted">Failed</dt>
                <dd>{importResult.failed}</dd>
              </div>
            </dl>
            {importResult.errors.length > 0 && (
              <div className="mt-3 overflow-x-auto">
                <table className="w-full border-collapse text-left text-xs">
                  <thead>
                    <tr className="border-b border-line text-ink-muted">
                      <th className="py-1 pr-3">Row</th>
                      <th className="py-1 pr-3">URL</th>
                      <th className="py-1">Reason</th>
                    </tr>
                  </thead>
                  <tbody>
                    {importResult.errors.map((err) => (
                      <tr key={`${err.index}-${err.url ?? ''}`} className="border-b border-line last:border-b-0">
                        <td className="py-1 pr-3">{err.index + 1}</td>
                        <td className="py-1 pr-3 break-all">{err.url ?? '-'}</td>
                        <td className="py-1">{err.reason}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}
      </div>
    </section>
  )
}
