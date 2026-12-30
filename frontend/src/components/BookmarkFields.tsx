import type { ReactNode } from 'react'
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
  publicHint,
  onPublicChange,
}: {
  bookmark?: Bookmark
  tags: string[]
  onTagsChange: (tags: string[]) => void
  tagDraft: string
  onTagDraftChange: (draft: string) => void
  onTagComposingChange?: (composing: boolean) => void
  publicHint?: ReactNode
  onPublicChange?: (isPublic: boolean) => void
}) {
  return (
    <>
      <TagInput
        value={tags}
        onChange={onTagsChange}
        draft={tagDraft}
        onDraftChange={onTagDraftChange}
        onComposingChange={onTagComposingChange}
      />
      <label className="block text-sm">
        Rating
        <select name="rate" defaultValue={bookmark?.rate ?? ''} className={inputClass}>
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
        <textarea name="note" rows={4} defaultValue={bookmark?.note ?? ''} className={inputClass} />
      </label>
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
