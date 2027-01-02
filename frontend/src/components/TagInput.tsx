import { useId, useState, type KeyboardEvent } from 'react'
import { MAX_TAGS_PER_BOOKMARK, validateTagName } from './bookmarkForm'
import { ErrorNotice } from './ErrorNotice'
import { TagCombobox } from './TagCombobox'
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
  externalError,
  label = 'Tags',
  placeholder = 'Add a tag and press Enter',
}: {
  value: string[]
  onChange: (tags: string[]) => void
  draft: string
  onDraftChange: (draft: string) => void
  onComposingChange?: (composing: boolean) => void
  externalError?: string
  label?: string
  placeholder?: string
}) {
  const inputId = useId()
  const errorId = useId()
  const [open, setOpen] = useState(false)
  const [composing, setComposing] = useState(false)
  const [inlineError, setInlineError] = useState<string>()
  const displayedError = inlineError ?? externalError

  const { suggestions, error, reload } = useTagSuggestions(draft, open && !composing)
  const filteredSuggestions = suggestions.filter((name) => !value.includes(name))

  function addTag(raw: string) {
    const name = raw.trim()
    if (!name) {
      setInlineError(undefined)
      onDraftChange('')
      return
    }
    if (value.includes(name)) {
      setInlineError(undefined)
      onDraftChange('')
      return
    }
    if (value.length >= MAX_TAGS_PER_BOOKMARK) {
      setInlineError(`At most ${MAX_TAGS_PER_BOOKMARK} tags are allowed.`)
      return
    }
    const validationError = validateTagName(name)
    if (validationError) {
      setInlineError(validationError)
      return
    }
    setInlineError(undefined)
    onChange([...value, name])
    onDraftChange('')
  }

  function removeTag(name: string) {
    setInlineError(undefined)
    onChange(value.filter((tag) => tag !== name))
  }

  function handleUnhandledKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'Backspace' && draft === '' && value.length > 0) {
      removeTag(value[value.length - 1])
    }
  }

  return (
    <div className="space-y-1.5">
      <label htmlFor={inputId} className="block text-sm">
        {label}
      </label>

      {value.length > 0 && (
        <ul aria-label="Selected tags" className="flex flex-wrap gap-1.5">
          {value.map((tag) => (
            <li
              key={tag}
              className="inline-flex items-center gap-1 rounded bg-surface-muted px-2 py-0.5 text-xs text-ink"
            >
              <span className="break-all">{tag}</span>
              <button
                type="button"
                aria-label={`Remove tag ${tag}`}
                onClick={() => removeTag(tag)}
                className="rounded px-0.5 text-ink-muted hover:bg-line hover:text-ink"
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      )}

      <TagCombobox
        id={inputId}
        value={draft}
        onChange={(next) => {
          onDraftChange(next)
          setInlineError(undefined)
        }}
        suggestions={filteredSuggestions}
        open={open}
        onOpenChange={setOpen}
        placeholder={placeholder}
        onSelect={addTag}
        onSubmit={addTag}
        onComposingChange={(next) => {
          setComposing(next)
          onComposingChange?.(next)
        }}
        onUnhandledKeyDown={handleUnhandledKeyDown}
        openOnChangeOnlyWhenFocused
        ariaInvalid={displayedError !== undefined}
        ariaDescribedBy={displayedError ? errorId : undefined}
      />

      {displayedError && (
        <p id={errorId} role="alert" className="text-xs text-danger-text">
          {displayedError}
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
