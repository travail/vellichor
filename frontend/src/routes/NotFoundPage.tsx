import { useDocumentTitle } from '../components/useDocumentTitle'

export function NotFoundPage() {
  useDocumentTitle('Page not found')
  return <p className="text-ink-muted">Page not found.</p>
}
