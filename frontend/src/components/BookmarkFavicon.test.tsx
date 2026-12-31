import { fireEvent, render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BookmarkFavicon } from './BookmarkFavicon'

describe('BookmarkFavicon', () => {
  it('renders nothing when url is missing', () => {
    const { container } = render(<BookmarkFavicon url={null} />)
    expect(container.querySelector('img')).not.toBeInTheDocument()
  })

  it('hides the favicon on error and shows it again when url changes', () => {
    const { container, rerender } = render(<BookmarkFavicon url="https://example.com/a.ico" />)
    const img = container.querySelector('img')
    expect(img).toHaveAttribute('src', 'https://example.com/a.ico')

    fireEvent.error(img!)
    expect(container.querySelector('img')).not.toBeInTheDocument()

    rerender(<BookmarkFavicon url="https://example.com/b.ico" />)
    expect(container.querySelector('img')).toHaveAttribute('src', 'https://example.com/b.ico')
  })
})
