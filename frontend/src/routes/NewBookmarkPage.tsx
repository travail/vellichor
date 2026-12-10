import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { createBookmark, type BookmarkInput } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { ErrorNotice } from '../components/ErrorNotice'

// The limits of the backend. Both count characters, not UTF-16 code units.
const MAX_TAG_LENGTH = 100
const MAX_NOTE_LENGTH = 2000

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
  const text = (name: string) => String(data.get(name) ?? '').trim()
  const rate = text('rate')
  return {
    url: text('url'),
    tags: text('tags')
      .split(',')
      .map((tag) => tag.trim())
      .filter(Boolean),
    rate: rate ? Number(rate) : null,
    note: text('note') || null,
    isPublic: data.has('isPublic'),
  }
}

// The generated request validation of the backend answers without a message
// that can be shown, so what it rejects is checked here first.
function validate({ url, tags, note }: BookmarkInput): string | undefined {
  if (!isWebURL(url)) return 'Enter a URL that starts with http:// or https://.'
  if (tags?.some((tag) => [...tag].length > MAX_TAG_LENGTH))
    return `Each tag must be at most ${MAX_TAG_LENGTH} characters.`
  if (note && [...note].length > MAX_NOTE_LENGTH) return `The memo must be at most ${MAX_NOTE_LENGTH} characters.`
}

function toFormError(error: unknown): ApiError {
  if (!(error instanceof ApiError)) return new ApiError(0, 'Cannot read the response', String(error))
  if (error.status === 409) return new ApiError(409, 'You have already bookmarked this URL.')
  // detail is set only by the generated validation, whose message is generic.
  if (error.status === 400 && error.detail) return new ApiError(400, 'The server rejected the input.')
  return error
}

const inputClass = 'mt-1 block w-full rounded border border-gray-300 px-3 py-2 text-sm'

export function NewBookmarkPage() {
  const navigate = useNavigate()
  const [error, setError] = useState<ApiError>()
  const [submitting, setSubmitting] = useState(false)
  // Saving can take seconds, and a user who has left the form must not be
  // pulled back to the list when it finishes.
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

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
      if (mounted.current) navigate('/')
    } catch (caught) {
      if (!mounted.current) return
      setError(toFormError(caught))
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
        <label className="block text-sm">
          Tags (comma-separated)
          <input type="text" name="tags" className={inputClass} />
        </label>
        <label className="block text-sm">
          Rating
          <select name="rate" defaultValue="" className={inputClass}>
            <option value="">No rating</option>
            {[1, 2, 3, 4, 5].map((rate) => (
              <option key={rate} value={rate} aria-label={`${rate} out of 5`}>
                {'★'.repeat(rate)}
              </option>
            ))}
          </select>
        </label>
        <label className="block text-sm">
          Memo (only you can see it)
          <textarea name="note" rows={4} className={inputClass} />
        </label>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" name="isPublic" />
          Public
        </label>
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
