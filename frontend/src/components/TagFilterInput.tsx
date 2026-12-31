import { useId, useState } from 'react'
import { TagCombobox } from './TagCombobox'
import { inputClass } from './ui'

/**
 * Single-tag autocomplete combobox for filtering the bookmark list.
 * Syncs with external value changes (e.g. Clear button or browser navigation).
 */
export function TagFilterInput({
  value,
  suggestions,
  open,
  onChange,
  onQueryChange,
  onOpenChange,
}: {
  value: string
  suggestions: string[]
  open: boolean
  onChange: (tag: string) => void
  onQueryChange: (query: string) => void
  onOpenChange: (open: boolean) => void
}) {
  const inputId = useId()
  const [draft, setDraft] = useState(value)
  const [appliedValue, setAppliedValue] = useState(value)
  const [sentValue, setSentValue] = useState(value)

  // Follow external changes such as Clear or browser back/forward without
  // overwriting newer text typed before our own change echoed back.
  if (appliedValue !== value) {
    setAppliedValue(value)
    if (value !== sentValue) {
      setDraft(value)
    }
    setSentValue(value)
  }

  function commit(nextTag: string) {
    const trimmed = nextTag.trim()
    setDraft(trimmed)
    setSentValue(trimmed)
    onQueryChange(trimmed)
    onOpenChange(false)
    onChange(trimmed)
  }

  return (
    <div className="relative min-w-44 max-w-56">
      <label htmlFor={inputId} className="block text-sm">
        Tag
      </label>
      <TagCombobox
        id={inputId}
        value={draft}
        onChange={(next) => {
          setDraft(next)
          onQueryChange(next)
        }}
        suggestions={suggestions}
        open={open}
        onOpenChange={onOpenChange}
        placeholder="Any tag"
        inputClassName={`${inputClass} ${draft ? 'pr-7' : ''}`}
        inputAdornment={
          draft && (
            <button
              type="button"
              aria-label="Clear tag"
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => commit('')}
              className="absolute top-1/2 right-2 -translate-y-1/2 rounded px-1 text-xs text-ink-muted hover:bg-surface-muted hover:text-ink"
            >
              ×
            </button>
          )
        }
        onSelect={commit}
        onSubmit={commit}
      />
    </div>
  )
}
