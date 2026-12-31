import { QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { queryClient } from '../api/queryClient'
import { TagInput } from './TagInput'

function ControlledTagInput({ initial = [] as string[] }) {
  const [tags, setTags] = useState(initial)
  const [draft, setDraft] = useState('')
  return (
    <QueryClientProvider client={queryClient}>
      <TagInput value={tags} onChange={setTags} draft={draft} onDraftChange={setDraft} />
    </QueryClientProvider>
  )
}

describe('TagInput', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('adds tags preserving commas and removes tags via button or Backspace', () => {
    render(<ControlledTagInput initial={['go']} />)
    const input = screen.getByRole('combobox', { name: 'Tags' })

    fireEvent.change(input, { target: { value: 'a,b' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByText('a,b')).toBeInTheDocument()
    expect(input).toHaveValue('')

    fireEvent.keyDown(input, { key: 'Backspace' })
    expect(screen.queryByText('a,b')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Remove tag go' }))
    expect(screen.queryByText('go')).not.toBeInTheDocument()
  })

  it('ignores Enter during IME composition', () => {
    render(<ControlledTagInput />)
    const input = screen.getByRole('combobox', { name: 'Tags' })

    fireEvent.compositionStart(input)
    fireEvent.change(input, { target: { value: 'にほんご' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.queryByRole('list', { name: 'Selected tags' })).not.toBeInTheDocument()

    fireEvent.compositionEnd(input)
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByText('にほんご')).toBeInTheDocument()
  })

  it('rejects tags longer than 100 characters or containing control characters', () => {
    render(<ControlledTagInput />)
    const input = screen.getByRole('combobox', { name: 'Tags' })

    fireEvent.change(input, { target: { value: 'x'.repeat(101) } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByRole('alert')).toHaveTextContent('at most 100 characters')

    fireEvent.change(input, { target: { value: 'bad\u0007tag' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByRole('alert')).toHaveTextContent('control characters')
  })

  it('fetches prefix suggestions on focus and selects via keyboard', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const fetch = vi.fn().mockImplementation(() =>
      Promise.resolve(
        Response.json({
          items: [
            { id: '1', name: 'go' },
            { id: '2', name: 'golang' },
          ],
          total: 2,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetch)

    render(<ControlledTagInput initial={['go']} />)
    const input = screen.getByRole('combobox', { name: 'Tags' })

    fireEvent.focus(input)
    fireEvent.change(input, { target: { value: 'g' } })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(250)
      await Promise.resolve()
      await Promise.resolve()
      await vi.advanceTimersByTimeAsync(0)
    })

    // Already selected "go" is excluded.
    expect(await screen.findByRole('option', { name: 'golang' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: 'go' })).not.toBeInTheDocument()

    fireEvent.keyDown(input, { key: 'ArrowDown' })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByText('golang')).toBeInTheDocument()
    expect(fetch).toHaveBeenCalledWith('/api/tags?q=g', expect.anything())
  })

  it('resets active option after selection while open, closes on Escape, and stays closed on unfocused change', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const fetch = vi.fn().mockImplementation(() =>
      Promise.resolve(
        Response.json({
          items: [
            { id: '1', name: 'go' },
            { id: '2', name: 'golang' },
          ],
          total: 2,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetch)

    render(<ControlledTagInput />)
    const input = screen.getByRole('combobox', { name: 'Tags' })

    // Changing while unfocused must not open the dropdown.
    fireEvent.change(input, { target: { value: 'g' } })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(250)
    })
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()

    fireEvent.focus(input)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(250)
      await Promise.resolve()
      await Promise.resolve()
      await vi.advanceTimersByTimeAsync(0)
    })

    // Selecting while menu remains open clears aria-selected on remaining options.
    expect(await screen.findByRole('option', { name: 'go' })).toBeInTheDocument()
    fireEvent.keyDown(input, { key: 'ArrowDown' })
    expect(screen.getByRole('option', { name: 'go' })).toHaveAttribute('aria-selected', 'true')
    fireEvent.mouseDown(screen.getByRole('option', { name: 'go' }))
    expect(screen.getByText('go')).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'golang' })).toHaveAttribute('aria-selected', 'false')

    fireEvent.keyDown(input, { key: 'Escape' })
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })

  it('supports a custom label prop so multiple inputs remain distinct', () => {
    render(
      <QueryClientProvider client={queryClient}>
        <TagInput label="Tags to add" value={[]} onChange={() => {}} draft="" onDraftChange={() => {}} />
        <TagInput label="Tags to remove" value={[]} onChange={() => {}} draft="" onDraftChange={() => {}} />
      </QueryClientProvider>,
    )
    expect(screen.getByRole('combobox', { name: 'Tags to add' })).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Tags to remove' })).toBeInTheDocument()
  })
})
