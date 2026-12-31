import { useId, type ReactNode } from 'react'
import type { Bookmark } from '../api/bookmarks'
import { TagInput } from './TagInput'
import { inputClass } from './ui'

/**
 * The fields of a bookmark other than its URL. Tags are controlled via TagInput;
 * the remaining fields are uncontrolled and read back with readBookmarkFields.
 * publicHint is shown while Public is checked.
 */
export function BookmarkFields({
  bookmark,
  tags,
  onTagsChange,
  tagDraft,
  onTagDraftChange,
  onTagComposingChange,
  tagsError,
  noteError,
  publicHint,
  onPublicChange,
}: {
  bookmark?: Bookmark
  tags: string[]
  onTagsChange: (tags: string[]) => void
  tagDraft: string
  onTagDraftChange: (draft: string) => void
  onTagComposingChange?: (composing: boolean) => void
  tagsError?: string
  noteError?: string
  publicHint?: ReactNode
  onPublicChange?: (isPublic: boolean) => void
}) {
  const noteErrorId = useId()

  return (
    <>
      <TagInput
        value={tags}
        onChange={onTagsChange}
        draft={tagDraft}
        onDraftChange={onTagDraftChange}
        onComposingChange={onTagComposingChange}
        externalError={tagsError}
      />
      <label className="block text-sm">
        Rating
        <select name="rate" defaultValue={bookmark?.rate ?? ''} className={inputClass}>
          <option value="">No rating</option>
          {[1, 2, 3, 4, 5].map((rate) => (
            <option key={rate} value={rate}>
              {`${'★'.repeat(rate)} (${rate}/5)`}
            </option>
          ))}
        </select>
      </label>
      <div>
        <label className="block text-sm">
          Memo (only you can see it)
          <textarea
            name="note"
            rows={4}
            defaultValue={bookmark?.note ?? ''}
            aria-invalid={noteError !== undefined}
            aria-describedby={noteError ? noteErrorId : undefined}
            className={inputClass}
          />
        </label>
        {noteError && (
          <p id={noteErrorId} role="alert" className="mt-1 text-xs text-danger-text">
            {noteError}
          </p>
        )}
      </div>
      <div>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            name="isPublic"
            defaultChecked={bookmark?.isPublic}
            onChange={(event) => onPublicChange?.(event.target.checked)}
          />
          Public
        </label>
        {publicHint}
      </div>
    </>
  )
}
