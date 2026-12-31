import { useEffect } from 'react'

export const APP_TITLE = 'vellichor'

export function formatDocumentTitle(title?: string): string {
  return title ? `${title} — ${APP_TITLE}` : APP_TITLE
}

/** Updates document.title while mounted. Leaves the fallback app name when omitted. */
export function useDocumentTitle(title?: string) {
  useEffect(() => {
    document.title = formatDocumentTitle(title)
  }, [title])
}
