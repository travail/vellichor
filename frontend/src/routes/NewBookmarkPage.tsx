import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { asApiError } from '../api/asApiError'
import { createBookmark, type BookmarkInput } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { invalidateBookmarksQueries } from '../api/queryKeys'
import { useIsMounted } from '../auth/useIsMounted'
import { BookmarkFields } from '../components/BookmarkFields'
import { mergeDraftTag, readBookmarkFields, validateBookmarkFields } from '../components/bookmarkForm'
import { ErrorNotice } from '../components/ErrorNotice'
import { PublicHint } from '../components/PublicHint'
import { useToast } from '../components/toast-context'
import { inputClass, primaryButtonClass } from '../components/ui'
import { isWebURL } from '../components/url'

function readForm(form: HTMLFormElement, tags: string[]): BookmarkInput {
  const data = new FormData(form)
  return { url: String(data.get('url') ?? '').trim(), ...readBookmarkFields(data, tags) }
}

function validate(input: BookmarkInput): string | undefined {
  if (!isWebURL(input.url)) return 'Enter a URL that starts with http:// or https://.'
  return validateBookmarkFields(input)
}

export function NewBookmarkPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { showToast } = useToast()
  const [tags, setTags] = useState<string[]>([])
  const [tagDraft, setTagDraft] = useState('')
  const [tagComposing, setTagComposing] = useState(false)
  const [isPublic, setPublic] = useState(false)
  const [validationError, setValidationError] = useState<ApiError>()
  const isMounted = useIsMounted()

  const createMutation = useMutation({
    mutationFn: (input: BookmarkInput) => createBookmark(input),
    // Hook-level callbacks still run after unmount so caches and feedback update.
    onSuccess: () => {
      void invalidateBookmarksQueries(queryClient)
      showToast('Bookmark saved.')
      if (isMounted()) navigate('/')
    },
  })

  const error =
    validationError ??
    (createMutation.error
      ? (() => {
          const failure = asApiError(createMutation.error)
          return failure.status === 409 ? new ApiError(409, 'You have already bookmarked this URL.') : failure
        })()
      : undefined)
  const submitting = createMutation.isPending

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const nextTags = tagComposing ? tags : mergeDraftTag(tags, tagDraft)
    const input = readForm(event.currentTarget, nextTags)
    const message = validate(input)
    if (message) {
      createMutation.reset()
      setValidationError(new ApiError(400, message))
      return
    }
    if (nextTags !== tags) {
      setTags(nextTags)
      setTagDraft('')
    }
    setValidationError(undefined)
    createMutation.mutate(input)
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
        <BookmarkFields
          tags={tags}
          onTagsChange={setTags}
          tagDraft={tagDraft}
          onTagDraftChange={setTagDraft}
          onTagComposingChange={setTagComposing}
          onPublicChange={setPublic}
          publicHint={isPublic && <PublicHint />}
        />
        <div className="flex items-center gap-4">
          <button type="submit" disabled={submitting} className={primaryButtonClass}>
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
