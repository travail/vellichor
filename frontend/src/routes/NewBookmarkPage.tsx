import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { asApiError } from '../api/asApiError'
import { createBookmark, type BookmarkInput } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { useIsMounted } from '../auth/useIsMounted'
import { BookmarkFields, inputClass } from '../components/BookmarkFields'
import { PublicHint } from '../components/PublicHint'
import { readBookmarkFields, validateBookmarkFields } from '../components/bookmarkForm'
import { ErrorNotice } from '../components/ErrorNotice'

function isWebURL(value: string): boolean {
  try {
    const { protocol } = new URL(value)
    return protocol === 'http:' || protocol === 'https:'
  } catch {
    return false
  }
}

function readForm(form: HTMLFormElement): BookmarkInput {
  const data = new FormData(form)
  return { url: String(data.get('url') ?? '').trim(), ...readBookmarkFields(data) }
}

function validate(input: BookmarkInput): string | undefined {
  if (!isWebURL(input.url)) return 'Enter a URL that starts with http:// or https://.'
  return validateBookmarkFields(input)
}

export function NewBookmarkPage() {
  const navigate = useNavigate()
  const [isPublic, setPublic] = useState(false)
  const [error, setError] = useState<ApiError>()
  const [submitting, setSubmitting] = useState(false)
  const isMounted = useIsMounted()

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const input = readForm(event.currentTarget)
    const message = validate(input)
    if (message) {
      setError(new ApiError(400, message))
      return
    }
    setError(undefined)
    setSubmitting(true)
    try {
      await createBookmark(input)
      if (isMounted()) navigate('/')
    } catch (caught) {
      if (!isMounted()) return
      const failure = asApiError(caught)
      setError(failure.status === 409 ? new ApiError(409, 'You have already bookmarked this URL.') : failure)
      setSubmitting(false)
    }
  }

  return (
    <div className="space-y-4">
      <h1 className="text-xl font-semibold">New bookmark</h1>
      {error && <ErrorNotice error={error} />}
      <form noValidate onSubmit={handleSubmit} className="space-y-4">
        <label className="block text-sm">
          URL
          <input type="url" name="url" required autoFocus placeholder="https://example.com/" className={inputClass} />
        </label>
        <BookmarkFields onPublicChange={setPublic} publicHint={isPublic && <PublicHint />} />
        <div className="flex items-center gap-4">
          <button
            type="submit"
            disabled={submitting}
            className="rounded bg-gray-900 px-4 py-2 text-sm text-white hover:bg-gray-700 disabled:opacity-50"
          >
            {submitting ? 'Saving…' : 'Save'}
          </button>
          {/* A request already sent cannot be taken back, so do not offer to cancel it. */}
          {!submitting && (
            <Link to="/" className="text-sm hover:underline">
              Cancel
            </Link>
          )}
        </div>
      </form>
    </div>
  )
}
