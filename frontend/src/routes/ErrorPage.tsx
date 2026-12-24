import { Link } from 'react-router'

export function ErrorPage() {
  return (
    <div className="space-y-4">
      <p className="text-red-700">Something went wrong.</p>
      <p>
        <Link to="/" className="text-sm underline">
          Back to bookmarks
        </Link>
      </p>
    </div>
  )
}
