import { useId, useState, type KeyboardEvent } from 'react'
import { MAX_TAGS_PER_BOOKMARK, validateTagName } from './bookmarkForm'
import { ErrorNotice } from './ErrorNotice'
import { inputClass } from './ui'
import { useTagSuggestions } from './useTagSuggestions'

/**
 * Multi-tag chip input with prefix autocomplete backed by GET /tags?q=.
 * Commas are preserved as literal characters inside tag names.
 */
export function TagInput({
  value,
  onChange,
  draft,
  onDraftChange,
  onComposingChange,
}: {
  value: string[]
  onChange: (tags: string[]) => void
  draft: string
  onDraftChange: (draft: string) => void
  onComposingChange?: (composing: boolean) => void
}) {
  const inputId = useId()
  const listboxId = useId()
  const [open, setOpen] = useState(false)
  const [composing, setComposing] = useState(false)
  const [activeIndex, setActiveIndex] = useState(-1)
  const [inlineError, setInlineError] = useState<string>()

  const { suggestions, error, reload } = useTagSuggestions(draft, open && !composing)
  const filteredSuggestions = suggestions.filter((name) => !value.includes(name))
  const showDropdown = open && filteredSuggestions.length > 0
  const activeOptionId =
    showDropdown && activeIndex >= 0 && activeIndex < filteredSuggestions.length
      ? `${listboxId}-opt-${activeIndex}`
      : undefined

  function addTag(raw: string): boolean {
    const name = raw.trim()
    if (!name) {
      setInlineError(undefined)
      onDraftChange('')
      return false
    }
    if (value.includes(name)) {
      setInlineError(undefined)
      onDraftChange('')
      setActiveIndex(-1)
      return true
    }
    if (value.length >= MAX_TAGS_PER_BOOKMARK) {
      setInlineError(`At most ${MAX_TAGS_PER_BOOKMARK} tags are allowed.`)
      return false
    }
    const validationError = validateTagName(name)
    if (validationError) {
      setInlineError(validationError)
      return false
    }
    setInlineError(undefined)
    onChange([...value, name])
    onDraftChange('')
    setActiveIndex(-1)
    return true
  }

  function removeTag(name: string) {
    setInlineError(undefined)
    onChange(value.filter((tag) => tag !== name))
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (composing || event.nativeEvent.isComposing) return

    if (event.key === 'ArrowDown') {
      if (filteredSuggestions.length === 0) return
      event.preventDefault()
      setOpen(true)
      setActiveIndex((prev) => (prev + 1) % filteredSuggestions.length)
      return
    }
    if (event.key === 'ArrowUp') {
      if (filteredSuggestions.length === 0) return
      event.preventDefault()
      setOpen(true)
      setActiveIndex((prev) => (prev <= 0 ? filteredSuggestions.length - 1 : prev - 1))
      return
    }
    if (event.key === 'Escape') {
      if (open) {
        event.preventDefault()
        setOpen(false)
        setActiveIndex(-1)
      }
      return
    }
    if (event.key === 'Enter') {
      event.preventDefault()
      if (showDropdown && activeIndex >= 0 && activeIndex < filteredSuggestions.length) {
        addTag(filteredSuggestions[activeIndex])
      } else {
        addTag(draft)
      }
      return
    }
    if (event.key === 'Backspace' && draft === '' && value.length > 0) {
      removeTag(value[value.length - 1])
    }
  }

  return (
    <div className="space-y-1.5">
      <label htmlFor={inputId} className="block text-sm">
        Tags
      </label>

      {value.length > 0 && (
        <ul aria-label="Selected tags" className="flex flex-wrap gap-1.5">
          {value.map((tag) => (
            <li
              key={tag}
              className="inline-flex items-center gap-1 rounded bg-gray-100 px-2 py-0.5 text-xs text-gray-800"
            >
              <span className="break-all">{tag}</span>
              <button
                type="button"
                aria-label={`Remove tag ${tag}`}
                onClick={() => removeTag(tag)}
                className="rounded px-0.5 text-gray-500 hover:bg-gray-200 hover:text-gray-800"
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      )}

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
          onChange={(event) => {
            onDraftChange(event.target.value)
            setInlineError(undefined)
            setActiveIndex(-1)
            if (document.activeElement === event.currentTarget) setOpen(true)
          }}
          onFocus={() => setOpen(true)}
          onBlur={() => {
            setOpen(false)
            setActiveIndex(-1)
          }}
          onCompositionStart={() => {
            setComposing(true)
            onComposingChange?.(true)
          }}
          onCompositionEnd={() => {
            setComposing(false)
            onComposingChange?.(false)
          }}
          onKeyDown={handleKeyDown}
          placeholder="Add a tag and press Enter"
          className={inputClass}
        />

        {showDropdown && (
          <ul
            id={listboxId}
            role="listbox"
            className="absolute z-20 mt-1 max-h-60 w-full overflow-y-auto rounded border border-gray-200 bg-white py-1 text-sm shadow-md"
          >
            {filteredSuggestions.map((name, index) => (
              <li
                key={name}
                id={`${listboxId}-opt-${index}`}
                role="option"
                aria-selected={index === activeIndex}
                onMouseDown={(event) => {
                  // Prevent input blur before selection runs.
                  event.preventDefault()
                  addTag(name)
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

      {inlineError && (
        <p role="alert" className="text-xs text-red-700">
          {inlineError}
        </p>
      )}
      {error && (
        <ErrorNotice
          error={error}
          onRetry={() => {
            setOpen(true)
            reload()
          }}
        />
      )}
    </div>
  )
}
