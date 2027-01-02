import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { TagList } from './TagList'

const tags = [
  { id: 't1', name: 'go', createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z' },
  { id: 't2', name: 'web', createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z' },
]

describe('TagList', () => {
  it('renders plain text items when onTagClick is omitted', () => {
    render(<TagList tags={tags} />)

    expect(screen.getByText('go')).toBeInTheDocument()
    expect(screen.getByText('web')).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('renders buttons with type="button" and calls onTagClick when clicked', () => {
    const onTagClick = vi.fn()
    render(<TagList tags={tags} onTagClick={onTagClick} />)

    const goButton = screen.getByRole('button', { name: 'go' })
    expect(goButton).toHaveAttribute('type', 'button')
    fireEvent.click(goButton)
    expect(onTagClick).toHaveBeenCalledWith('go')
  })
})
