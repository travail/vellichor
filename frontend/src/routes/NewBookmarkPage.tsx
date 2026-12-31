import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { asApiError } from '../api/asApiError'
import { createBookmark, type BookmarkInput } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { invalidateBookmarksQueries } from '../api/queryKeys'
import { useIsMounted } from '../auth/useIsMounted'
import { BookmarkFields } from '../components/BookmarkFields'
import {
  mergeDraftTag,
  readBookmarkFields,
  validateBookmarkFieldErrors,
  type BookmarkFieldErrors,
} from '../components/bookmarkForm'
import { ErrorNotice } from '../components/ErrorNotice'
import { PublicHint } from '../components/PublicHint'
import { useToast } from '../components/toast-context'
import { inputClass, primaryButtonClass } from '../components/ui'
import { isWebURL } from '../components/url'
import { useUnsavedChangesWarning } from '../components/useUnsavedChangesWarning'

function readForm(form: HTMLFormElement, tags: string[]): BookmarkInput {
  const data = new FormData(form)
  return { url: String(data.get('url') ?? '').trim(), ...readBookmarkFields(data, tags) }
}

function validate(input: BookmarkInput): BookmarkFieldErrors {
  const errors = validateBookmarkFieldErrors(input)
  if (!isWebURL(input.url)) errors.url = 'Enter a URL that starts with http:// or https://.'
  return errors
}

export function NewBookmarkPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { showToast } = useToast()
  const urlErrorId = useId()
  const [tags, setTags] = useState<string[]>([])
  const [tagDraft, setTagDraft] = useState('')
  const [tagComposing, setTagComposing] = useState(false)
  const [isPublic, setPublic] = useState(false)
  const [fieldErrors, setFieldErrors] = useState<BookmarkFieldErrors>({})
  const [isDirty, setIsDirty] = useState(false)
  const isMounted = useIsMounted()

  const createMutation = useMutation({
    mutationFn: (input: BookmarkInput) => createBookmark(input),
    // Hook-level callbacks still run after unmount so caches and feedback update.
    onSuccess: () => {
      allowNavigation()
      setIsDirty(false)
      void invalidateBookmarksQueries(queryClient)
      showToast('Bookmark saved.')
      if (isMounted()) void navigate('/')
    },
  })

  const submitting = createMutation.isPending
  const { allowNavigation } = useUnsavedChangesWarning(isDirty && !submitting)

  const apiError = createMutation.error
    ? (() => {
        const failure = asApiError(createMutation.error)
        return failure.status === 409 ? new ApiError(409, 'You have already bookmarked this URL.') : failure
      })()
    : undefined

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const nextTags = tagComposing ? tags : mergeDraftTag(tags, tagDraft)
    const input = readForm(event.currentTarget, nextTags)
    const errors = validate(input)
    if (Object.keys(errors).length > 0) {
      createMutation.reset()
      setFieldErrors(errors)
      return
    }
    if (nextTags !== tags) {
      setTags(nextTags)
      setTagDraft('')
    }
    setFieldErrors({})
    createMutation.mutate(input)
  }

  return (
    <div className="space-y-4">
      <h1 className="text-xl font-semibold">New bookmark</h1>
      {apiError && <ErrorNotice error={apiError} />}
      <form
        noValidate
        onSubmit={handleSubmit}
        onChange={() => setIsDirty(true)}
        onInput={() => setIsDirty(true)}
        className="space-y-4"
      >
        <div>
          <label className="block text-sm">
            URL
            <input
              type="url"
              name="url"
              required
              placeholder="https://example.com/"
              aria-invalid={fieldErrors.url !== undefined}
              aria-describedby={fieldErrors.url ? urlErrorId : undefined}
              className={inputClass}
            />
          </label>
          {fieldErrors.url && (
            <p id={urlErrorId} role="alert" className="mt-1 text-xs text-danger-text">
              {fieldErrors.url}
            </p>
          )}
        </div>
        <BookmarkFields
          tags={tags}
          onTagsChange={(next) => {
            setIsDirty(true)
            setTags(next)
          }}
          tagDraft={tagDraft}
          onTagDraftChange={(next) => {
            if (next !== tagDraft) setIsDirty(true)
            setTagDraft(next)
          }}
          onTagComposingChange={setTagComposing}
          tagsError={fieldErrors.tags}
          noteError={fieldErrors.note}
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
