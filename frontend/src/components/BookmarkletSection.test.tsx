import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { buildBookmarkletCode } from './bookmarklet'
import { BookmarkletSection } from './BookmarkletSection'

describe('BookmarkletSection', () => {
  it('builds a safe bookmarklet URL referencing the current origin', () => {
    const code = buildBookmarkletCode('https://vellichor.example.com')
    expect(code).toContain('javascript:void(window.open(')
    expect(code).toContain('"https://vellichor.example.com/bookmarks/new?url="')
    expect(code).toContain('encodeURIComponent(location.href)')
    expect(code).toContain('encodeURIComponent(document.title)')
    expect(code).toContain('"_blank","noopener"')
  })

  it('copies the bookmarklet code to the clipboard', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })

    render(<BookmarkletSection />)
    fireEvent.click(screen.getByRole('button', { name: 'Copy bookmarklet' }))

    expect(await screen.findByText('Copied.')).toBeInTheDocument()
    expect(writeText).toHaveBeenCalledWith(buildBookmarkletCode(window.location.origin))
  })

  it('shows a fallback error message when clipboard write fails', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('denied'))
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })

    render(<BookmarkletSection />)
    fireEvent.click(screen.getByRole('button', { name: 'Copy bookmarklet' }))

    expect(
      await screen.findByText('Could not copy automatically. Select the code above and copy it manually.'),
    ).toBeInTheDocument()
  })
})
