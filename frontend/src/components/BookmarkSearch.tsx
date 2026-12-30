import { useEffect, useEffectEvent, useRef, useState, type FormEvent } from 'react'
import type { BookmarkFilters } from '../api/bookmarks'
import { ApiError } from '../api/client'
import { hasFilters, noFilters } from './bookmarkFilters'
import { ErrorNotice } from './ErrorNotice'
import { TagFilterInput } from './TagFilterInput'
import { inputClass } from './ui'
import { useTagSuggestions } from './useTagSuggestions'

// How long typing must pause before the search text is applied.
const DEBOUNCE_MS = 400

/**
 * The search box and the filters of the bookmark list. onChange gets replace
 * for a change made by typing, which should not add a history entry.
 */
export function BookmarkSearch({
  filters,
  onChange,
}: {
  filters: BookmarkFilters
  onChange: (filters: BookmarkFilters, replace?: boolean) => void
}) {
  const input = useRef<HTMLInputElement>(null)
  // What is typed, which is applied only after a pause or Enter.
  const [draft, setDraft] = useState(filters.q)
  const [appliedQ, setAppliedQ] = useState(filters.q)
  // The q last asked for, which may not be in the URL yet.
  const [sentQ, setSentQ] = useState(filters.q)
  // Text still being composed with an input method is not a search term yet.
  const [composing, setComposing] = useState(false)

  const [tagQuery, setTagQuery] = useState(filters.tag)
  const [tagMenuOpen, setTagMenuOpen] = useState(false)
  const { suggestions: tagSuggestions, error, reload } = useTagSuggestions(tagQuery, tagMenuOpen)

  // The URL can change from outside, for instance with the back button.
  if (appliedQ !== filters.q) {
    setAppliedQ(filters.q)
    // Our own change coming back must not overwrite what was typed since.
    if (filters.q !== sentQ) setDraft(filters.q)
    setSentQ(filters.q)
  }

  const applyDraft = useEffectEvent(() => {
    setSentQ(draft.trim())
    onChange({ ...filters, q: draft.trim() }, true)
  })

  useEffect(() => {
    if (composing || draft.trim() === filters.q) return
    const timer = setTimeout(applyDraft, DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [draft, composing, filters.q])

  // The other controls apply at once, together with what has been typed.
  function apply(changed: Partial<BookmarkFilters>) {
    setSentQ(draft.trim())
    onChange({ ...filters, q: draft.trim(), ...changed })
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    if (draft.trim() !== filters.q) apply({})
  }

  return (
    <div className="space-y-2">
      <form role="search" onSubmit={handleSubmit} className="flex flex-wrap items-end gap-3">
        <label className="block min-w-60 flex-1 text-sm">
          Search title, description, URL and note
          <input
            ref={input}
            type="search"
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            onCompositionStart={() => setComposing(true)}
            onCompositionEnd={() => setComposing(false)}
            className={inputClass}
          />
        </label>
        <TagFilterInput
          value={filters.tag}
          suggestions={tagSuggestions}
          open={tagMenuOpen}
          onChange={(tag) => apply({ tag })}
          onQueryChange={setTagQuery}
          onOpenChange={setTagMenuOpen}
        />
        <label className="block text-sm">
          Minimum rating
          <select
            value={filters.rate ?? ''}
            onChange={(event) => apply({ rate: Number(event.target.value) || undefined })}
            className={inputClass}
          >
            <option value="">Any rating</option>
            {[1, 2, 3, 4, 5].map((rate) => (
              <option key={rate} value={rate} aria-label={`${rate} out of 5 or higher`}>
                {'★'.repeat(rate) + (rate < 5 ? ' or higher' : '')}
              </option>
            ))}
          </select>
        </label>
        {(draft !== '' || hasFilters(filters)) && (
          <button
            type="button"
            onClick={() => {
              setDraft('')
              setSentQ('')
              setTagQuery('')
              onChange(noFilters)
              // This button disappears, so the focus needs another place.
              input.current?.focus()
            }}
            className="rounded border border-gray-300 px-3 py-2 text-sm hover:bg-gray-50"
          >
            Clear
          </button>
        )}
      </form>
      {/* Say what failed: the list below may have loaded, or show its own error. */}
      {error && (
        <ErrorNotice
          error={new ApiError(error.status, `Cannot load the tags. ${error.message}`)}
          onRetry={() => {
            setTagMenuOpen(true)
            reload()
          }}
        />
      )}
    </div>
  )
}
