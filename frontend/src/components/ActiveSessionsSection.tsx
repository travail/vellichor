import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { listSessions, revokeOtherSessions, revokeSession } from '../api/account'
import { asApiError } from '../api/asApiError'
import { ApiError } from '../api/client'
import { sessionKeys } from '../api/queryKeys'
import { useAuth } from '../auth/auth-context'
import { useIsMounted } from '../auth/useIsMounted'
import { ErrorNotice } from './ErrorNotice'
import { dangerButtonClass, secondaryButtonClass } from './ui'

export function ActiveSessionsSection() {
  const { clearSession } = useAuth()
  const queryClient = useQueryClient()
  const isMounted = useIsMounted()

  const {
    data,
    isLoading,
    error: rawLoadError,
    refetch,
  } = useQuery({
    queryKey: sessionKeys.list(),
    queryFn: ({ signal }) => listSessions(signal),
    staleTime: 0,
    gcTime: 0,
  })
  const loadError = rawLoadError ? asApiError(rawLoadError) : undefined

  const [actionError, setActionError] = useState<ApiError>()
  const [actionMessage, setActionMessage] = useState<string>()
  const [pendingId, setPendingId] = useState<string>()
  const [revokingOthers, setRevokingOthers] = useState(false)

  const sessions = data?.sessions ?? []
  const hasOtherSessions = sessions.some((s) => !s.isCurrent)

  async function handleRevoke(id: string, isCurrent: boolean) {
    setActionError(undefined)
    setActionMessage(undefined)
    setPendingId(id)
    try {
      await revokeSession(id)
      if (isCurrent) {
        clearSession()
        return
      }
      await queryClient.invalidateQueries({ queryKey: sessionKeys.list() })
      if (!isMounted()) return
      setActionMessage('Session signed out.')
    } catch (caught) {
      if (!isMounted()) return
      setActionError(asApiError(caught))
    } finally {
      if (isMounted()) setPendingId(undefined)
    }
  }

  async function handleRevokeOthers() {
    setActionError(undefined)
    setActionMessage(undefined)
    setRevokingOthers(true)
    try {
      await revokeOtherSessions()
      await queryClient.invalidateQueries({ queryKey: sessionKeys.list() })
      if (!isMounted()) return
      setActionMessage('Signed out of all other devices.')
    } catch (caught) {
      if (!isMounted()) return
      setActionError(asApiError(caught))
    } finally {
      if (isMounted()) setRevokingOthers(false)
    }
  }

  return (
    <section className="space-y-3 border-t border-line pt-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-lg font-medium">Active sessions</h2>
        {hasOtherSessions && (
          <button
            type="button"
            disabled={revokingOthers || pendingId !== undefined}
            onClick={() => void handleRevokeOthers()}
            className={secondaryButtonClass}
          >
            Sign out all other devices
          </button>
        )}
      </div>

      {actionError && <ErrorNotice error={actionError} />}
      {actionMessage && <p className="text-sm text-success-text">{actionMessage}</p>}

      {loadError ? (
        <ErrorNotice error={loadError} onRetry={() => void refetch()} />
      ) : isLoading ? (
        <p className="text-sm text-ink-muted">Loading sessions...</p>
      ) : sessions.length === 0 ? (
        <p className="text-sm text-ink-muted">No active sessions.</p>
      ) : (
        <ul className="divide-y divide-line rounded border border-line text-sm">
          {sessions.map((session) => (
            <li key={session.id} className="flex flex-wrap items-center justify-between gap-3 p-3">
              <div className="min-w-0 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium break-all">
                    {session.userAgent || 'Unknown device'}
                  </span>
                  {session.isCurrent && (
                    <span className="rounded bg-surface-subtle px-2 py-0.5 text-xs font-medium text-ink">
                      Current session
                    </span>
                  )}
                </div>
                <p className="text-xs text-ink-muted">
                  {session.ipAddress ? `IP: ${session.ipAddress} · ` : ''}
                  Last active: {new Date(session.lastActiveAt).toLocaleString()} · Expires:{' '}
                  {new Date(session.expiresAt).toLocaleString()}
                </p>
              </div>
              <button
                type="button"
                disabled={revokingOthers || pendingId !== undefined}
                onClick={() => void handleRevoke(session.id, session.isCurrent)}
                className={session.isCurrent ? dangerButtonClass : secondaryButtonClass}
              >
                {session.isCurrent ? 'Sign out' : 'Revoke'}
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
