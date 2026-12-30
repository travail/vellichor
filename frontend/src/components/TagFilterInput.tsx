import { useId, useState, type KeyboardEvent } from 'react'
import { inputClass } from './ui'

/**
 * Single-tag autocomplete combobox for filtering the bookmark list.
 * Syncs with external value changes (e.g. Clear button or browser navigation).
 */
export function TagFilterInput({
  value,
  suggestions,
  onChange,
  onQueryChange,
  onOpenChange,
}: {
  value: string
  suggestions: string[]
  onChange: (tag: string) => void
  onQueryChange: (query: string) => void
  onOpenChange: (open: boolean) => void
}) {
  const inputId = useId()
  const listboxId = useId()
  const [draft, setDraft] = useState(value)
  const [appliedValue, setAppliedValue] = useState(value)
  const [sentValue, setSentValue] = useState(value)
  const [open, setOpen] = useState(false)
  const [composing, setComposing] = useState(false)
  const [activeIndex, setActiveIndex] = useState(-1)

  // Follow external changes such as Clear or browser back/forward without
  // overwriting newer text typed before our own change echoed back.
  if (appliedValue !== value) {
    setAppliedValue(value)
    if (value !== sentValue) {
      setDraft(value)
    }
    setSentValue(value)
  }

  const showDropdown = open && suggestions.length > 0
  const activeOptionId =
    showDropdown && activeIndex >= 0 && activeIndex < suggestions.length
      ? `${listboxId}-opt-${activeIndex}`
      : undefined

  function setMenuOpen(next: boolean) {
    setOpen(next)
    onOpenChange(next)
    if (!next) setActiveIndex(-1)
  }

  function commit(nextTag: string) {
    const trimmed = nextTag.trim()
    setDraft(trimmed)
    setSentValue(trimmed)
    onQueryChange(trimmed)
    setMenuOpen(false)
    onChange(trimmed)
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (composing || event.nativeEvent.isComposing) return

    if (event.key === 'ArrowDown') {
      if (suggestions.length === 0) return
      event.preventDefault()
      setMenuOpen(true)
      setActiveIndex((prev) => (prev + 1) % suggestions.length)
      return
    }
    if (event.key === 'ArrowUp') {
      if (suggestions.length === 0) return
      event.preventDefault()
      setMenuOpen(true)
      setActiveIndex((prev) => (prev <= 0 ? suggestions.length - 1 : prev - 1))
      return
    }
    if (event.key === 'Escape') {
      if (open) {
        event.preventDefault()
        setMenuOpen(false)
      }
      return
    }
    if (event.key === 'Enter') {
      event.preventDefault()
      if (showDropdown && activeIndex >= 0 && activeIndex < suggestions.length) {
        commit(suggestions[activeIndex])
      } else {
        commit(draft)
      }
    }
  }

  return (
    <div className="relative min-w-44 max-w-56">
      <label htmlFor={inputId} className="block text-sm">
        Tag
      </label>
      <div className="relative">
        <input
          id={inputId}
          type="text"
          role="combobox"
          aria-expanded={showDropdown}
          aria-controls={listboxId}
          aria-autocomplete="list"
          aria-activedescendant={activeOptionId}
          value={draft}
          placeholder="Any tag"
          onChange={(event) => {
            const next = event.target.value
            setDraft(next)
            onQueryChange(next)
            setActiveIndex(-1)
            setMenuOpen(true)
          }}
          onFocus={() => setMenuOpen(true)}
          onBlur={() => setMenuOpen(false)}
          onCompositionStart={() => setComposing(true)}
          onCompositionEnd={() => setComposing(false)}
          onKeyDown={handleKeyDown}
          className={`${inputClass} ${draft ? 'pr-7' : ''}`}
        />
        {draft && (
          <button
            type="button"
            aria-label="Clear tag"
            onMouseDown={(event) => {
              event.preventDefault()
              commit('')
            }}
            className="absolute top-1/2 right-2 -translate-y-1/2 rounded px-1 text-xs text-gray-500 hover:bg-gray-100 hover:text-gray-800"
          >
            ×
          </button>
        )}
      </div>

      {showDropdown && (
        <ul
          id={listboxId}
          role="listbox"
          className="absolute z-20 mt-1 max-h-60 w-full overflow-y-auto rounded border border-gray-200 bg-white py-1 text-sm shadow-md"
        >
          {suggestions.map((name, index) => (
            <li
              key={name}
              id={`${listboxId}-opt-${index}`}
              role="option"
              aria-selected={index === activeIndex}
              onMouseDown={(event) => {
                // Prevent input blur before selection runs.
                event.preventDefault()
                commit(name)
              }}
              onMouseEnter={() => setActiveIndex(index)}
              className={`cursor-pointer px-3 py-1.5 break-all ${
                index === activeIndex ? 'bg-gray-100 text-gray-900' : 'text-gray-700 hover:bg-gray-50'
              }`}
            >
              {name}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
