import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { deleteBookmark, getBookmark, updateBookmark, type Bookmark } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { useApiResource } from '../api/useApiResource'
import { useAuth } from '../auth/auth-context'
import { BookmarkFields } from '../components/BookmarkFields'
import { readBookmarkFields, toFormError, validateBookmarkFields } from '../components/bookmarkForm'
import { ErrorNotice } from '../components/ErrorNotice'

const buttonClass = 'rounded border border-gray-300 px-4 py-2 text-sm hover:bg-gray-50 disabled:opacity-50'
const dangerClass = 'rounded bg-red-700 px-4 py-2 text-sm text-white hover:bg-red-600 disabled:opacity-50'

// The list passes its query string in the location state, so that leaving this
// page returns to the page of the list the user came from.
function useListPath(): string {
  const state = useLocation().state as { listSearch?: string } | null
  return `/${state?.listSearch ?? ''}`
}

function PublicHint() {
  const { auth } = useAuth()
  if (auth.status !== 'signed-in') return null
  const path = `/@${encodeURIComponent(auth.user.name)}`
  return (
    <p className="mt-1 text-sm text-gray-500">
      Anyone can see your public bookmarks, without their memos, at{' '}
      {/* Opens a new tab, so that following it does not discard unsaved input. */}
      <a href={path} target="_blank" rel="noreferrer" className="break-all underline">
        {window.location.origin + path}
      </a>
    </p>
  )
}

function EditForm({ bookmark }: { bookmark: Bookmark }) {
  const navigate = useNavigate()
  const listPath = useListPath()
  const [isPublic, setPublic] = useState(bookmark.isPublic)
  const [error, setError] = useState<ApiError>()
  const [pending, setPending] = useState<'save' | 'delete'>()
  // Undefined until first opened, so that Delete takes the focus back only after
  // the confirmation was closed.
  const [confirming, setConfirming] = useState<boolean>()
  // A request can take seconds, and a user who has left the page must not be
  // pulled back to the list when it finishes.
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  async function send(action: 'save' | 'delete', request: () => Promise<unknown>) {
    setError(undefined)
    setPending(action)
    try {
      await request()
      // A deleted bookmark must not be reachable with the back button.
      if (mounted.current) navigate(listPath, { replace: action === 'delete' })
    } catch (caught) {
      if (!mounted.current) return
      const failure = toFormError(caught)
      setError(failure.status === 404 ? new ApiError(404, 'This bookmark no longer exists.') : failure)
      setPending(undefined)
    }
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const fields = readBookmarkFields(data)
    // A tag may contain a comma, which the text field cannot express, so the
    // tags are sent as they were unless the field has been edited.
    const original = bookmark.tags.map((tag) => tag.name)
    if (data.get('tags') === original.join(', ')) fields.tags = original
    const message = validateBookmarkFields(fields)
    if (message) {
      setError(new ApiError(400, message))
      return
    }
    void send('save', () => updateBookmark(bookmark.id, { url: bookmark.page.url, ...fields }))
  }

  return (
    <div className="space-y-4">
      {error && <ErrorNotice error={error} />}
      <form noValidate onSubmit={handleSubmit} className="space-y-4">
        <BookmarkFields bookmark={bookmark} onPublicChange={setPublic} publicHint={isPublic && <PublicHint />} />
        <div className="flex items-center gap-4">
          <button
            type="submit"
            disabled={pending !== undefined}
            className="rounded bg-gray-900 px-4 py-2 text-sm text-white hover:bg-gray-700 disabled:opacity-50"
          >
            {pending === 'save' ? 'Saving…' : 'Save'}
          </button>
          {/* A request already sent cannot be taken back, so do not offer to cancel it. */}
          {pending === undefined && (
            <Link to={listPath} className="text-sm hover:underline">
              Cancel
            </Link>
          )}
        </div>
      </form>

      <div className="border-t border-gray-200 pt-4">
        {confirming ? (
          <div
            role="alertdialog"
            aria-labelledby="delete-question"
            onKeyDown={(event) => {
              if (event.key === 'Escape' && pending === undefined) setConfirming(false)
            }}
            className="space-y-3 rounded border border-red-200 bg-red-50 p-4"
          >
            <p id="delete-question" className="text-sm">
              Delete this bookmark? This cannot be undone.
            </p>
            <div className="flex items-center gap-3">
              <button
                type="button"
                disabled={pending !== undefined}
                onClick={() => void send('delete', () => deleteBookmark(bookmark.id))}
                className={dangerClass}
              >
                {pending === 'delete' ? 'Deleting…' : 'Delete bookmark'}
              </button>
              <button
                type="button"
                autoFocus
                disabled={pending !== undefined}
                onClick={() => setConfirming(false)}
                className={`${buttonClass} bg-white`}
              >
                Keep
              </button>
            </div>
          </div>
        ) : (
          <button
            type="button"
            autoFocus={confirming === false}
            disabled={pending !== undefined}
            onClick={() => setConfirming(true)}
            className={buttonClass}
          >
            Delete
          </button>
        )}
      </div>
    </div>
  )
}

export function BookmarkPage() {
  const { id = '' } = useParams()
  const listPath = useListPath()
  const { data, error, loading, reload } = useApiResource((signal) => getBookmark(id, signal), [id])
  // An id that is not a UUID is answered with 400, and names no bookmark either.
  const loadError = error?.status === 400 ? new ApiError(404, 'bookmark not found') : error

  return (
    <div className="space-y-4">
      <h1 className="text-xl font-semibold">Edit bookmark</h1>
      {/* Retrying cannot bring back a bookmark that is not there. */}
      {loadError && <ErrorNotice error={loadError} onRetry={loadError.status === 404 ? undefined : reload} />}
      {loading && <p className="text-gray-500">Loading…</p>}
      {error && (
        <Link to={listPath} className="text-sm underline">
          Back to bookmarks
        </Link>
      )}
      {data && (
        <>
          {/* The title and the URL come from the page and cannot be edited. */}
          <div>
            <h2 className="font-medium break-words">{data.page.title || data.page.url}</h2>
            <a href={data.page.url} target="_blank" rel="noreferrer" className="text-sm break-all text-gray-500 hover:underline">
              {data.page.url}
            </a>
          </div>
          <EditForm key={data.id} bookmark={data} />
        </>
      )}
    </div>
  )
}
