import type { ReactNode } from 'react'
import type { Bookmark } from '../api/bookmarks'

export const inputClass = 'mt-1 block w-full rounded border border-gray-300 px-3 py-2 text-sm'

/**
 * The uncontrolled fields of a bookmark other than its URL, read back with
 * readBookmarkFields. publicHint is shown while Public is checked.
 */
export function BookmarkFields({
  bookmark,
  publicHint,
  onPublicChange,
}: {
  bookmark?: Bookmark
  publicHint?: ReactNode
  onPublicChange?: (isPublic: boolean) => void
}) {
  return (
    <>
      <label className="block text-sm">
        Tags (comma-separated)
        <input
          type="text"
          name="tags"
          defaultValue={bookmark?.tags.map((tag) => tag.name).join(', ')}
          className={inputClass}
        />
      </label>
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
