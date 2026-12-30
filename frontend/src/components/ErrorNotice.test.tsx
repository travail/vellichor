// An example of a component test.
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { ErrorNotice } from './ErrorNotice'

describe('ErrorNotice', () => {
  it('shows the message and not internal cause or metadata', () => {
    render(
      <ErrorNotice
        error={new ApiError(500, 'Request failed', {
          code: 'internal_error',
          requestId: 'req-123',
          cause: new Error('pq: internal'),
        })}
      />,
    )

    expect(screen.getByRole('alert')).toHaveTextContent('Request failed')
    expect(screen.queryByText(/pq: internal/)).not.toBeInTheDocument()
    expect(screen.queryByText(/req-123/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('calls onRetry', () => {
    const onRetry = vi.fn()
    render(<ErrorNotice error={new ApiError(0, 'Cannot reach the server')} onRetry={onRetry} />)

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(onRetry).toHaveBeenCalledOnce()
  })
})
