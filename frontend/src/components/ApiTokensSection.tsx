import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { asApiError } from '../api/asApiError'
import { ApiError } from '../api/client'
import { apiTokenKeys } from '../api/queryKeys'
import {
  createAPIToken,
  listAPITokens,
  revokeAPIToken,
  type APIToken,
  type APITokenScope,
} from '../api/tokens'
import { useIsMounted } from '../auth/useIsMounted'
import { ErrorNotice } from './ErrorNotice'
import { dangerButtonClass, inputClass, primaryButtonClass, secondaryButtonClass } from './ui'

const ALL_SCOPES: { value: APITokenScope; label: string; description: string }[] = [
  { value: 'bookmarks:read', label: 'bookmarks:read', description: 'List and read bookmarks and tags' },
  { value: 'bookmarks:write', label: 'bookmarks:write', description: 'Create, update, delete, and import bookmarks' },
]

function tokenStatus(token: APIToken): 'Active' | 'Revoked' | 'Expired' {
  if (token.revokedAt) return 'Revoked'
  if (token.expiresAt && new Date(token.expiresAt).getTime() <= Date.now()) return 'Expired'
  return 'Active'
}

function formatDateTime(value: string | null | undefined): string {
  if (!value) return 'Never'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}

export function ApiTokensSection() {
  const queryClient = useQueryClient()
  const isMounted = useIsMounted()

  const {
    data: tokenList,
    error: rawLoadError,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: apiTokenKeys.list(),
    queryFn: ({ signal }) => listAPITokens(signal),
    staleTime: 0,
  })
  const loadError = rawLoadError ? asApiError(rawLoadError) : undefined

  const [name, setName] = useState('')
  const [selectedScopes, setSelectedScopes] = useState<APITokenScope[]>(['bookmarks:read', 'bookmarks:write'])
  const [expiryChoice, setExpiryChoice] = useState('90')
  const [createPending, setCreatePending] = useState(false)
  const [createError, setCreateError] = useState<ApiError>()
  const [createdToken, setCreatedToken] = useState<string>()
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>('idle')

  const [revokingId, setRevokingId] = useState<string>()
  const [revokeError, setRevokeError] = useState<ApiError>()

  function toggleScope(scope: APITokenScope) {
    setSelectedScopes((prev) =>
      prev.includes(scope) ? prev.filter((item) => item !== scope) : [...prev, scope],
    )
  }

  async function handleCreateSubmit(event: FormEvent) {
    event.preventDefault()
    setCreateError(undefined)
    setCreatedToken(undefined)
    setCopyState('idle')

    const trimmedName = name.trim()
    if (!trimmedName) {
      setCreateError(new ApiError(400, 'Enter a token name.'))
      return
    }
    if (selectedScopes.length === 0) {
      setCreateError(new ApiError(400, 'Select at least one scope.'))
      return
    }

    setCreatePending(true)
    try {
      const response = await createAPIToken({
        name: trimmedName,
        scopes: selectedScopes,
        ...(expiryChoice ? { expiresInDays: Number(expiryChoice) } : {}),
      })
      await queryClient.invalidateQueries({ queryKey: apiTokenKeys.all })
      if (!isMounted()) return
      setCreatedToken(response.token)
      setName('')
    } catch (caught) {
      if (!isMounted()) return
      setCreateError(asApiError(caught))
    } finally {
      if (isMounted()) setCreatePending(false)
    }
  }

  async function handleCopyToken() {
    if (!createdToken) return
    try {
      await navigator.clipboard.writeText(createdToken)
      if (isMounted()) setCopyState('copied')
    } catch {
      if (isMounted()) setCopyState('failed')
    }
  }

  async function handleRevoke(id: string) {
    setRevokeError(undefined)
    setRevokingId(id)
    try {
      await revokeAPIToken(id)
      await queryClient.invalidateQueries({ queryKey: apiTokenKeys.all })
    } catch (caught) {
      if (!isMounted()) return
      setRevokeError(asApiError(caught))
    } finally {
      if (isMounted()) setRevokingId(undefined)
    }
  }

  const tokens = tokenList?.items ?? []

  return (
    <section className="space-y-6 border-t border-line pt-6" aria-labelledby="api-tokens-heading">
      <div>
        <h2 id="api-tokens-heading" className="text-lg font-medium">
          API tokens
        </h2>
        <p className="mt-1 text-sm text-ink-muted">
          Create Personal Access Tokens for browser extensions or CLI tools using Bearer authentication.
          Tokens cannot manage other tokens or account settings.
        </p>
      </div>

      {createdToken && (
        <div role="status" className="space-y-2 rounded border border-line bg-surface-muted p-4">
          <p className="text-sm font-medium">Token created. Copy it now — you will not be able to see it again.</p>
          <div className="flex flex-wrap items-center gap-2">
            <code className="break-all rounded border border-line bg-surface px-2 py-1 font-mono text-xs">
              {createdToken}
            </code>
            <button type="button" onClick={() => void handleCopyToken()} className={secondaryButtonClass}>
              Copy token
            </button>
            {copyState === 'copied' && <span className="text-xs text-success-text">Copied.</span>}
            {copyState === 'failed' && (
              <span role="alert" className="text-xs text-danger-text">
                Could not copy automatically.
              </span>
            )}
          </div>
        </div>
      )}

      <form className="max-w-md space-y-4" onSubmit={handleCreateSubmit} noValidate>
        <h3 className="text-sm font-medium">Create a new token</h3>
        {createError && <ErrorNotice error={createError} />}
        <label className="block text-sm">
          Token name
          <input
            type="text"
            value={name}
            onChange={(event) => setName(event.target.value)}
            maxLength={100}
            placeholder="e.g. Browser extension"
            className={inputClass}
          />
        </label>
        <fieldset className="space-y-2">
          <legend className="text-sm">Scopes</legend>
          {ALL_SCOPES.map(({ value, label, description }) => {
            const checkboxId = `api-token-scope-${value.replace(':', '-')}`
            return (
              <div key={value} className="flex items-start gap-2 text-sm">
                <input
                  id={checkboxId}
                  type="checkbox"
                  checked={selectedScopes.includes(value)}
                  onChange={() => toggleScope(value)}
                  className="mt-1"
                />
                <label htmlFor={checkboxId} className="cursor-pointer">
                  <span className="font-mono text-xs">{label}</span>
                  <span className="block text-xs text-ink-muted">{description}</span>
                </label>
              </div>
            )
          })}
        </fieldset>
        <label className="block text-sm">
          Expiration
          <select
            value={expiryChoice}
            onChange={(event) => setExpiryChoice(event.target.value)}
            className={inputClass}
          >
            <option value="30">30 days</option>
            <option value="90">90 days</option>
            <option value="365">365 days</option>
            <option value="">No expiration</option>
          </select>
        </label>
        <button type="submit" disabled={createPending} className={primaryButtonClass}>
          {createPending ? 'Creating…' : 'Create token'}
        </button>
      </form>

      <div className="space-y-3">
        <h3 className="text-sm font-medium">Existing tokens</h3>
        {revokeError && <ErrorNotice error={revokeError} />}
        {loadError && <ErrorNotice error={loadError} onRetry={() => void refetch()} />}
        {isLoading && <p className="text-sm text-ink-muted">Loading tokens…</p>}
        {!isLoading && !loadError && tokens.length === 0 && (
          <p className="text-sm text-ink-muted">No API tokens yet.</p>
        )}
        {tokens.length > 0 && (
          <ul className="divide-y divide-line rounded border border-line">
            {tokens.map((token) => {
              const status = tokenStatus(token)
              return (
                <li key={token.id} className="flex flex-wrap items-center justify-between gap-4 p-4 text-sm">
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{token.name}</span>
                      <code className="rounded bg-surface-muted px-1.5 py-0.5 font-mono text-xs text-ink-muted">
                        {token.tokenPrefix}…
                      </code>
                      <span className="rounded border border-line px-1.5 py-0.5 text-xs">
                        {status}
                      </span>
                    </div>
                    <p className="text-xs text-ink-muted">
                      Scopes: {token.scopes.join(', ')}
                    </p>
                    <p className="text-xs text-ink-muted">
                      Created: {formatDateTime(token.createdAt)} · Last used: {formatDateTime(token.lastUsedAt)} · Expires:{' '}
                      {token.expiresAt ? formatDateTime(token.expiresAt) : 'Never'}
                    </p>
                  </div>
                  {status !== 'Revoked' && (
                    <button
                      type="button"
                      disabled={revokingId === token.id}
                      onClick={() => void handleRevoke(token.id)}
                      className={dangerButtonClass}
                    >
                      {revokingId === token.id ? 'Revoking…' : 'Revoke'}
                    </button>
                  )}
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </section>
  )
}
