import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { TagFilterInput } from './TagFilterInput'

function ControlledTagFilterInput({
  initial = '',
  suggestions = ['go', 'golang'],
  onChange = vi.fn(),
  onQueryChange = vi.fn(),
}: {
  initial?: string
  suggestions?: string[]
  onChange?: (tag: string) => void
  onQueryChange?: (query: string) => void
}) {
  const [value, setValue] = useState(initial)
  const [open, setOpen] = useState(false)
  return (
    <TagFilterInput
      value={value}
      suggestions={suggestions}
      open={open}
      onChange={(next) => {
        setValue(next)
        onChange(next)
      }}
      onQueryChange={onQueryChange}
      onOpenChange={setOpen}
    />
  )
}

describe('TagFilterInput', () => {
  it('navigates suggestions with ArrowDown/ArrowUp, selects with Enter, and closes on Escape', () => {
    const onChange = vi.fn()
    render(<ControlledTagFilterInput onChange={onChange} />)
    const input = screen.getByRole('combobox', { name: 'Tag' })

    fireEvent.focus(input)
    expect(screen.getByRole('listbox')).toBeInTheDocument()

    fireEvent.keyDown(input, { key: 'ArrowDown' })
    expect(screen.getByRole('option', { name: 'go' })).toHaveAttribute('aria-selected', 'true')

    fireEvent.keyDown(input, { key: 'ArrowUp' })
    expect(screen.getByRole('option', { name: 'golang' })).toHaveAttribute('aria-selected', 'true')

    fireEvent.keyDown(input, { key: 'Escape' })
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()

    fireEvent.keyDown(input, { key: 'ArrowDown' })
    expect(screen.getByRole('option', { name: 'go' })).toHaveAttribute('aria-selected', 'true')

    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onChange).toHaveBeenCalledWith('go')
    expect(input).toHaveValue('go')
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })

  it('ignores Enter during IME composition', () => {
    const onChange = vi.fn()
    render(<ControlledTagFilterInput onChange={onChange} />)
    const input = screen.getByRole('combobox', { name: 'Tag' })

    fireEvent.compositionStart(input)
    fireEvent.change(input, { target: { value: 'にほんご' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onChange).not.toHaveBeenCalled()

    fireEvent.compositionEnd(input)
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onChange).toHaveBeenCalledWith('にほんご')
  })

  it('selects a suggestion on mouseDown without losing focus prematurely and clears via button', () => {
    const onChange = vi.fn()
    render(<ControlledTagFilterInput onChange={onChange} />)
    const input = screen.getByRole('combobox', { name: 'Tag' })

    fireEvent.focus(input)
    fireEvent.mouseDown(screen.getByRole('option', { name: 'golang' }))
    expect(onChange).toHaveBeenCalledWith('golang')
    expect(input).toHaveValue('golang')

    fireEvent.click(screen.getByRole('button', { name: 'Clear tag' }))
    expect(onChange).toHaveBeenLastCalledWith('')
    expect(input).toHaveValue('')
  })

  it('syncs draft when value changes externally', () => {
    const { rerender } = render(
      <TagFilterInput
        value="go"
        suggestions={[]}
        open={false}
        onChange={vi.fn()}
        onQueryChange={vi.fn()}
        onOpenChange={vi.fn()}
      />,
    )
    const input = screen.getByRole('combobox', { name: 'Tag' })
    expect(input).toHaveValue('go')

    rerender(
      <TagFilterInput
        value="rust"
        suggestions={[]}
        open={false}
        onChange={vi.fn()}
        onQueryChange={vi.fn()}
        onOpenChange={vi.fn()}
      />,
    )
    expect(input).toHaveValue('rust')
  })
})
