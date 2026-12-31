import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ApiTokensSection } from './ApiTokensSection'

function renderSection(fetchImpl: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchImpl)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ApiTokensSection />
    </QueryClientProvider>,
  )
}

describe('ApiTokensSection', () => {
  it('lists existing tokens and creates a new token showing the plaintext once', async () => {
    const fetchMock = vi.fn().mockImplementation((url: string, init?: RequestInit) => {
      if (url === '/api/tokens' && (!init || !init.method || init.method === 'GET')) {
        return Promise.resolve(
          Response.json({
            items: [
              {
                id: 'tok-1',
                name: 'CLI',
                tokenPrefix: 'vlch_abcdef1',
                scopes: ['bookmarks:read'],
                expiresAt: null,
                lastUsedAt: null,
                revokedAt: null,
                createdAt: '2027-01-01T00:00:00Z',
              },
            ],
          }),
        )
      }
      if (url === '/api/tokens' && init?.method === 'POST') {
        return Promise.resolve(
          Response.json(
            {
              token: 'vlch_secret_token_value',
              apiToken: {
                id: 'tok-2',
                name: 'Extension',
                tokenPrefix: 'vlch_secret_',
                scopes: ['bookmarks:read', 'bookmarks:write'],
                expiresAt: null,
                lastUsedAt: null,
                revokedAt: null,
                createdAt: '2027-01-01T00:00:00Z',
              },
            },
            { status: 201 },
          ),
        )
      }
      return Promise.resolve(new Response(null, { status: 204 }))
    })

    renderSection(fetchMock)

    expect(await screen.findByText('CLI')).toBeInTheDocument()
    expect(screen.getByText('vlch_abcdef1…')).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Token name'), { target: { value: 'Extension' } })
    fireEvent.change(screen.getByLabelText('Expiration'), { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create token' }))

    expect(await screen.findByText('vlch_secret_token_value')).toBeInTheDocument()
    const postCall = fetchMock.mock.calls.find((call) => call[1]?.method === 'POST')
    expect(postCall).toBeDefined()
    expect(JSON.parse(postCall![1].body)).toEqual({
      name: 'Extension',
      scopes: ['bookmarks:read', 'bookmarks:write'],
    })
  })

  it('revokes an existing token', async () => {
    const fetchMock = vi.fn().mockImplementation((url: string, init?: RequestInit) => {
      if (url === '/api/tokens' && (!init || !init.method || init.method === 'GET')) {
        return Promise.resolve(
          Response.json({
            items: [
              {
                id: 'tok-1',
                name: 'Old token',
                tokenPrefix: 'vlch_old1234',
                scopes: ['bookmarks:read'],
                expiresAt: null,
                lastUsedAt: null,
                revokedAt: null,
                createdAt: '2027-01-01T00:00:00Z',
              },
            ],
          }),
        )
      }
      if (url === '/api/tokens/tok-1' && init?.method === 'DELETE') {
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      return Promise.resolve(Response.json({ items: [] }))
    })

    renderSection(fetchMock)

    expect(await screen.findByText('Old token')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }))

    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith('/api/tokens/tok-1', expect.objectContaining({ method: 'DELETE' }))
    })
  })
})
