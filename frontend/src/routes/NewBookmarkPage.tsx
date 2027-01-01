import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { asApiError } from '../api/asApiError'
import { createBookmark, type BookmarkInput } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { invalidateBookmarksQueries } from '../api/queryKeys'
import { useIsMounted } from '../auth/useIsMounted'
import { BookmarkFields } from '../components/BookmarkFields'
import {
  MAX_CUSTOM_TITLE_LENGTH,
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

function sanitizePrefillTitle(raw: string | null): string {
  if (!raw) return ''
  let cleaned = ''
  for (const ch of raw) {
    const code = ch.codePointAt(0)
    if (code !== undefined && (code <= 0x1f || (code >= 0x7f && code <= 0x9f))) {
      cleaned += ' '
    } else {
      cleaned += ch
    }
  }
  const trimmed = cleaned.replace(/\s+/g, ' ').trim()
  if (!trimmed) return ''
  return [...trimmed].slice(0, MAX_CUSTOM_TITLE_LENGTH).join('')
}

function readPrefillUrl(raw: string | null): string {
  const trimmed = (raw ?? '').trim()
  return isWebURL(trimmed) ? trimmed : ''
}

function readForm(form: HTMLFormElement, tags: string[]): BookmarkInput {
  const data = new FormData(form)
  const customTitle = String(data.get('customTitle') ?? '').trim() || null
  return {
    url: String(data.get('url') ?? '').trim(),
    customTitle,
    ...readBookmarkFields(data, tags),
  }
}

function validate(input: BookmarkInput): BookmarkFieldErrors {
  const errors = validateBookmarkFieldErrors(input)
  if (!isWebURL(input.url)) errors.url = 'Enter a URL that starts with http:// or https://.'
  return errors
}

export function NewBookmarkPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const queryClient = useQueryClient()
  const { showToast } = useToast()
  const urlErrorId = useId()
  const customTitleErrorId = useId()
  const customTitleHelpId = useId()
  // Read query parameters only on initial mount so user edits are not overwritten.
  const [initialUrl] = useState(() => readPrefillUrl(searchParams.get('url')))
  const [initialTitle] = useState(() => sanitizePrefillTitle(searchParams.get('title')))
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
        return failure.status === 409
          ? new ApiError(409, 'You have already bookmarked this URL.', {
              code: failure.code,
              requestId: failure.requestId,
              existingBookmarkId: failure.existingBookmarkId,
            })
          : failure
      })()
    : undefined
  const existingBookmarkAction = apiError?.existingBookmarkId ? (
    <Link
      to={`/bookmarks/${encodeURIComponent(apiError.existingBookmarkId)}`}
      className="rounded border border-line-strong bg-surface px-3 py-1 text-sm text-ink hover:bg-surface-subtle"
    >
      Open existing bookmark
    </Link>
  ) : undefined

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
      {apiError && <ErrorNotice error={apiError} action={existingBookmarkAction} />}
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
              defaultValue={initialUrl}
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
        <div>
          <label className="block text-sm">
            Title
            <input
              type="text"
              name="customTitle"
              defaultValue={initialTitle}
              aria-invalid={fieldErrors.customTitle !== undefined}
              aria-describedby={
                fieldErrors.customTitle ? `${customTitleErrorId} ${customTitleHelpId}` : customTitleHelpId
              }
              className={inputClass}
            />
            <span id={customTitleHelpId} className="mt-1 block text-xs text-ink-muted">
              Leave blank to use the fetched page title.
            </span>
          </label>
          {fieldErrors.customTitle && (
            <p id={customTitleErrorId} role="alert" className="mt-1 text-xs text-danger-text">
              {fieldErrors.customTitle}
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
