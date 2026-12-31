import { useId, useState, type KeyboardEvent, type ReactNode } from 'react'
import { inputClass } from './ui'

/**
 * Shared autocomplete combobox handling IME composition guards, keyboard navigation,
 * ARIA attributes, and the dropdown listbox.
 */
export function TagCombobox({
  id,
  value,
  onChange,
  suggestions,
  open,
  onOpenChange,
  placeholder,
  inputClassName = inputClass,
  inputAdornment,
  onSelect,
  onSubmit,
  onComposingChange,
  onUnhandledKeyDown,
  openOnChangeOnlyWhenFocused = false,
  ariaInvalid,
  ariaDescribedBy,
}: {
  id: string
  value: string
  onChange: (value: string) => void
  suggestions: string[]
  open: boolean
  onOpenChange: (open: boolean) => void
  placeholder?: string
  inputClassName?: string
  inputAdornment?: ReactNode
  onSelect: (name: string) => void
  onSubmit: (value: string) => void
  onComposingChange?: (composing: boolean) => void
  onUnhandledKeyDown?: (event: KeyboardEvent<HTMLInputElement>) => void
  openOnChangeOnlyWhenFocused?: boolean
  ariaInvalid?: boolean
  ariaDescribedBy?: string
}) {
  const listboxId = useId()
  const [composing, setComposing] = useState(false)
  const [activeIndex, setActiveIndex] = useState(-1)
  const [prevOpen, setPrevOpen] = useState(open)

  // Follow external close transitions without triggering react-hooks/set-state-in-effect.
  if (prevOpen !== open) {
    setPrevOpen(open)
    if (!open) setActiveIndex(-1)
  }

  const showDropdown = open && suggestions.length > 0
  const activeOptionId =
    showDropdown && activeIndex >= 0 && activeIndex < suggestions.length
      ? `${listboxId}-opt-${activeIndex}`
      : undefined

  function closeMenu() {
    onOpenChange(false)
    setActiveIndex(-1)
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (composing || event.nativeEvent.isComposing) return

    if (event.key === 'ArrowDown') {
      if (suggestions.length === 0) return
      event.preventDefault()
      onOpenChange(true)
      setActiveIndex((prev) => (prev + 1) % suggestions.length)
      return
    }
    if (event.key === 'ArrowUp') {
      if (suggestions.length === 0) return
      event.preventDefault()
      onOpenChange(true)
      setActiveIndex((prev) => (prev <= 0 ? suggestions.length - 1 : prev - 1))
      return
    }
    if (event.key === 'Escape') {
      if (open) {
        event.preventDefault()
        closeMenu()
      }
      return
    }
    if (event.key === 'Enter') {
      event.preventDefault()
      setActiveIndex(-1)
      if (showDropdown && activeIndex >= 0 && activeIndex < suggestions.length) {
        onSelect(suggestions[activeIndex])
      } else {
        onSubmit(value)
      }
      return
    }
    onUnhandledKeyDown?.(event)
  }

  return (
    <div className="relative">
      <input
        id={id}
        type="text"
        role="combobox"
        aria-expanded={showDropdown}
        aria-controls={listboxId}
        aria-autocomplete="list"
        aria-activedescendant={activeOptionId}
        aria-invalid={ariaInvalid}
        aria-describedby={ariaDescribedBy}
        value={value}
        placeholder={placeholder}
        onChange={(event) => {
          onChange(event.target.value)
          setActiveIndex(-1)
          if (!openOnChangeOnlyWhenFocused || document.activeElement === event.currentTarget) {
            onOpenChange(true)
          }
        }}
        onFocus={() => onOpenChange(true)}
        onBlur={closeMenu}
        onCompositionStart={() => {
          setComposing(true)
          onComposingChange?.(true)
        }}
        onCompositionEnd={() => {
          setComposing(false)
          onComposingChange?.(false)
        }}
        onKeyDown={handleKeyDown}
        className={inputClassName}
      />
      {inputAdornment}

      {showDropdown && (
        <ul
          id={listboxId}
          role="listbox"
          className="absolute z-20 mt-1 max-h-60 w-full overflow-y-auto rounded border border-line bg-surface py-1 text-sm shadow-md"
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
                setActiveIndex(-1)
                onSelect(name)
              }}
              onMouseEnter={() => setActiveIndex(index)}
              className={`cursor-pointer px-3 py-1.5 break-all ${
                index === activeIndex ? 'bg-surface-muted text-ink' : 'text-ink-secondary hover:bg-surface-subtle'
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
