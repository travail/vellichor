import { useEffect, useEffectEvent, useRef, useState, type FormEvent } from 'react'
import type { BookmarkFilters, BookmarkSort, MetaStatus, TagMode } from '../api/bookmarks'
import { hasFilters, noFilters } from './bookmarkFilters'
import { TagInput } from './TagInput'
import { inputClass, secondaryButtonClass } from './ui'

// How long typing must pause before the search or domain text is applied.
const DEBOUNCE_MS = 400

function isEditableElement(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  if (target.isContentEditable) return true
  const tagName = target.tagName
  return tagName === 'INPUT' || tagName === 'TEXTAREA' || tagName === 'SELECT'
}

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
  const [composingQ, setComposingQ] = useState(false)

  const [domainDraft, setDomainDraft] = useState(filters.domain)
  const [appliedDomain, setAppliedDomain] = useState(filters.domain)
  const [sentDomain, setSentDomain] = useState(filters.domain)
  const [composingDomain, setComposingDomain] = useState(false)

  const [tagDraft, setTagDraft] = useState('')

  // The URL can change from outside, for instance with the back button.
  if (appliedQ !== filters.q) {
    setAppliedQ(filters.q)
    // Our own change coming back must not overwrite what was typed since.
    if (filters.q !== sentQ) setDraft(filters.q)
    setSentQ(filters.q)
  }

  if (appliedDomain !== filters.domain) {
    setAppliedDomain(filters.domain)
    if (filters.domain !== sentDomain) setDomainDraft(filters.domain)
    setSentDomain(filters.domain)
  }

  const applyDraft = useEffectEvent(() => {
    setSentQ(draft.trim())
    onChange({ ...filters, q: draft.trim() }, true)
  })

  useEffect(() => {
    if (composingQ || draft.trim() === filters.q) return
    const timer = setTimeout(applyDraft, DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [draft, composingQ, filters.q])

  const applyDomainDraft = useEffectEvent(() => {
    setSentDomain(domainDraft.trim())
    onChange({ ...filters, domain: domainDraft.trim() }, true)
  })

  useEffect(() => {
    if (composingDomain || domainDraft.trim() === filters.domain) return
    const timer = setTimeout(applyDomainDraft, DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [domainDraft, composingDomain, filters.domain])

  // Press '/' outside form fields to focus the search input.
  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (
        event.defaultPrevented ||
        event.isComposing ||
        event.key !== '/' ||
        event.ctrlKey ||
        event.metaKey ||
        event.altKey ||
        isEditableElement(event.target)
      ) {
        return
      }
      event.preventDefault()
      input.current?.focus()
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [])

  // The other controls apply at once, together with what has been typed.
  function apply(changed: Partial<BookmarkFilters>) {
    setSentQ(draft.trim())
    setSentDomain(domainDraft.trim())
    onChange({ ...filters, q: draft.trim(), domain: domainDraft.trim(), ...changed })
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    if (draft.trim() !== filters.q || domainDraft.trim() !== filters.domain) {
      apply({})
    }
  }

  return (
    <div className="space-y-3">
      <form role="search" onSubmit={handleSubmit} className="space-y-3">
        <div className="flex flex-wrap items-end gap-3">
          <label className="block min-w-60 flex-1 text-sm">
            Search title, description, URL and note
            <input
              ref={input}
              type="search"
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              onCompositionStart={() => setComposingQ(true)}
              onCompositionEnd={() => setComposingQ(false)}
              placeholder="Press / to focus"
              className={inputClass}
            />
          </label>
          <label className="block text-sm">
            Sort
            <select
              value={filters.sort}
              onChange={(event) => apply({ sort: event.target.value as BookmarkSort })}
              className={inputClass}
            >
              <option value="created_desc">Newest first</option>
              <option value="created_asc">Oldest first</option>
              <option value="updated_desc">Recently updated</option>
              <option value="updated_asc">Least recently updated</option>
              <option value="rate_desc">Highest rated</option>
              <option value="rate_asc">Lowest rated</option>
            </select>
          </label>
          {(draft !== '' || tagDraft !== '' || domainDraft !== '' || hasFilters(filters)) && (
            <button
              type="button"
              onClick={() => {
                setDraft('')
                setSentQ('')
                setDomainDraft('')
                setSentDomain('')
                setTagDraft('')
                onChange(noFilters)
                // This button disappears, so the focus needs another place.
                input.current?.focus()
              }}
              className={secondaryButtonClass}
            >
              Clear
            </button>
          )}
        </div>

        <div className="flex flex-wrap items-end gap-3">
          <div className="min-w-60 flex-1">
            <TagInput
              label="Tags"
              placeholder="Filter by tags and press Enter"
              value={filters.tags}
              onChange={(tags) =>
                apply({
                  tags,
                  untagged: tags.length > 0 ? undefined : filters.untagged,
                })
              }
              draft={tagDraft}
              onDraftChange={setTagDraft}
            />
          </div>
          <label className="block text-sm">
            Tag match
            <select
              value={filters.tagMode}
              onChange={(event) => apply({ tagMode: event.target.value as TagMode })}
              className={inputClass}
            >
              <option value="and">All (AND)</option>
              <option value="or">Any (OR)</option>
            </select>
          </label>
          <label className="flex items-center gap-1.5 py-2 text-sm">
            <input
              type="checkbox"
              checked={filters.untagged === true}
              onChange={(event) => {
                if (event.target.checked) {
                  setTagDraft('')
                  apply({ untagged: true, tags: [] })
                } else {
                  apply({ untagged: undefined })
                }
              }}
              className="h-4 w-4 rounded border-line-strong"
            />
            Untagged only
          </label>
          <label className="block text-sm">
            Minimum rating
            <select
              value={filters.rate ?? ''}
              onChange={(event) => apply({ rate: Number(event.target.value) || undefined })}
              className={inputClass}
            >
              <option value="">Any rating</option>
              {[1, 2, 3, 4, 5].map((rate) => (
                <option key={rate} value={rate}>
                  {`${'★'.repeat(rate)} (${rate}/5${rate < 5 ? ' or higher' : ''})`}
                </option>
              ))}
            </select>
          </label>
          <label className="block text-sm">
            Visibility
            <select
              value={filters.isPublic === undefined ? '' : String(filters.isPublic)}
              onChange={(event) => {
                const v = event.target.value
                apply({ isPublic: v === '' ? undefined : v === 'true' })
              }}
              className={inputClass}
            >
              <option value="">All</option>
              <option value="true">Public</option>
              <option value="false">Private</option>
            </select>
          </label>
          <label className="block text-sm">
            Metadata
            <select
              value={filters.metaStatus ?? ''}
              onChange={(event) => {
                const v = event.target.value
                apply({ metaStatus: v === '' ? undefined : (v as MetaStatus) })
              }}
              className={inputClass}
            >
              <option value="">All</option>
              <option value="pending">Pending</option>
              <option value="fetched">Fetched</option>
              <option value="failed">Failed</option>
            </select>
          </label>
          <label className="block min-w-40 text-sm">
            Domain
            <input
              type="text"
              value={domainDraft}
              onChange={(event) => setDomainDraft(event.target.value)}
              onCompositionStart={() => setComposingDomain(true)}
              onCompositionEnd={() => setComposingDomain(false)}
              placeholder="e.g. github.com"
              className={inputClass}
            />
          </label>
        </div>
      </form>
    </div>
  )
}
