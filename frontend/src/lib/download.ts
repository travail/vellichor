const pad = (n: number) => String(n).padStart(2, '0')

// The date is the user's own, not the UTC one of toISOString().
export function exportFileName(date: Date, ext: 'html' | 'json' | 'csv' = 'html'): string {
  const day = `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
  return `vellichor-bookmarks-${day}.${ext}`
}

// The API requires the session cookie, so trigger download via fetch + blob.
export function saveBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
  // Some browsers read the URL after click() has returned.
  setTimeout(() => URL.revokeObjectURL(url), 60_000)
}
