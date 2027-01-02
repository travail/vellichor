import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { asApiError } from '../api/asApiError'
import {
  deleteAccount,
  getMyAccount,
  requestEmailChange,
  setPassword,
  unlinkGoogle,
  updateUsername,
  type Account,
} from '../api/account'
import { ApiError } from '../api/client'
import { accountKeys, sessionKeys } from '../api/queryKeys'
import { useAuth } from '../auth/auth-context'
import {
  MAX_USERNAME_LENGTH,
  MIN_USERNAME_LENGTH,
  passwordProblem,
  usernameProblem,
} from '../auth/authValidation'
import { useIsMounted } from '../auth/useIsMounted'
import { ActiveSessionsSection } from '../components/ActiveSessionsSection'
import { ApiTokensSection } from '../components/ApiTokensSection'
import { BookmarkDataSection } from '../components/BookmarkDataSection'
import { BookmarkletSection } from '../components/BookmarkletSection'
import { ErrorNotice } from '../components/ErrorNotice'
import { GoogleAuthButton } from '../components/GoogleAuthButton'
import { PageSkeleton } from '../components/Skeleton'
import { dangerButtonClass, inputClass, primaryButtonClass } from '../components/ui'

export function AccountSettingsPage() {
  const { updateUser, clearSession } = useAuth()
  const queryClient = useQueryClient()
  const isMounted = useIsMounted()
  const {
    data: account,
    error: rawLoadError,
    refetch,
  } = useQuery({
    queryKey: accountKeys.me(),
    queryFn: ({ signal }) => getMyAccount(signal),
    staleTime: 0,
    gcTime: 0,
  })
  const loadError = rawLoadError ? asApiError(rawLoadError) : undefined

  const [nameDraft, setNameDraft] = useState<string>()
  const [nameSubmitted, setNameSubmitted] = useState(false)
  const [nameError, setNameError] = useState<ApiError>()
  const [nameMessage, setNameMessage] = useState<string>()
  const [namePending, setNamePending] = useState(false)

  const [newEmail, setNewEmail] = useState('')
  const [emailPassword, setEmailPassword] = useState('')
  const [emailError, setEmailError] = useState<ApiError>()
  const [emailMessage, setEmailMessage] = useState<string>()
  const [emailPending, setEmailPending] = useState(false)

  const [deletePassword, setDeletePassword] = useState('')
  const [confirmName, setConfirmName] = useState('')
  const [deleteError, setDeleteError] = useState<ApiError>()
  const [deletePending, setDeletePending] = useState(false)

  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmNewPassword, setConfirmNewPassword] = useState('')
  const [passwordSubmitted, setPasswordSubmitted] = useState(false)
  const [passwordError, setPasswordError] = useState<ApiError>()
  const [passwordMessage, setPasswordMessage] = useState<string>()
  const [passwordPending, setPasswordPending] = useState(false)

  const [googlePending, setGooglePending] = useState(false)
  const [unlinkPassword, setUnlinkPassword] = useState('')
  const [googleError, setGoogleError] = useState<ApiError>()
  const [googleMessage, setGoogleMessage] = useState<string>()

  const name = nameDraft ?? account?.name ?? ''
  const nameValidationError = nameDraft !== undefined || nameSubmitted ? usernameProblem(name) : undefined
  const newPasswordValidationError =
    newPassword !== '' || passwordSubmitted ? passwordProblem(newPassword) : undefined
  const confirmPasswordValidationError =
    (confirmNewPassword !== '' || passwordSubmitted) && confirmNewPassword !== newPassword
      ? 'Passwords do not match.'
      : undefined

  async function handleUsernameSubmit(event: FormEvent) {
    event.preventDefault()
    setNameSubmitted(true)
    setNameError(undefined)
    setNameMessage(undefined)
    if (usernameProblem(name)) return
    setNamePending(true)
    try {
      const updated = await updateUsername({ name })
      updateUser(updated)
      // Keep cached account state consistent only if the entry is still active in cache.
      queryClient.setQueryData<Account>(accountKeys.me(), (prev) =>
        prev ? { ...prev, name: updated.name, updatedAt: updated.updatedAt } : prev,
      )
      if (!isMounted()) return
      setNameDraft(undefined)
      setNameSubmitted(false)
      setNameMessage('Username updated.')
    } catch (caught) {
      if (!isMounted()) return
      setNameError(asApiError(caught))
    } finally {
      if (isMounted()) setNamePending(false)
    }
  }

  async function handleEmailChangeSubmit(event: FormEvent) {
    event.preventDefault()
    setEmailError(undefined)
    setEmailMessage(undefined)
    setEmailPending(true)
    try {
      await requestEmailChange({
        newEmail,
        ...(account?.hasPassword ? { password: emailPassword } : {}),
      })
      if (!isMounted()) return
      setNewEmail('')
      setEmailPassword('')
      setEmailMessage('Request accepted. Email delivery is not configured yet, so no email was sent.')
    } catch (caught) {
      if (!isMounted()) return
      setEmailError(asApiError(caught))
    } finally {
      if (isMounted()) setEmailPending(false)
    }
  }

  async function handleDeleteSubmit(event: FormEvent) {
    event.preventDefault()
    setDeleteError(undefined)
    setDeletePending(true)
    try {
      await deleteAccount(
        account?.hasPassword ? { password: deletePassword } : { confirmName },
      )
      clearSession()
    } catch (caught) {
      if (!isMounted()) return
      setDeleteError(asApiError(caught))
      setDeletePending(false)
    }
  }

  async function handlePasswordSubmit(event: FormEvent) {
    event.preventDefault()
    setPasswordSubmitted(true)
    setPasswordError(undefined)
    setPasswordMessage(undefined)
    if (passwordProblem(newPassword) || confirmNewPassword !== newPassword) return
    setPasswordPending(true)
    try {
      await setPassword({
        ...(account?.hasPassword ? { currentPassword } : {}),
        newPassword,
      })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: accountKeys.me() }),
        queryClient.invalidateQueries({ queryKey: sessionKeys.list() }),
      ])
      if (!isMounted()) return
      setCurrentPassword('')
      setNewPassword('')
      setConfirmNewPassword('')
      setPasswordSubmitted(false)
      setPasswordMessage(account?.hasPassword ? 'Password updated.' : 'Password set.')
    } catch (caught) {
      if (!isMounted()) return
      setPasswordError(asApiError(caught))
    } finally {
      if (isMounted()) setPasswordPending(false)
    }
  }

  async function handleGoogleUnlinkSubmit(event: FormEvent) {
    event.preventDefault()
    setGoogleError(undefined)
    setGoogleMessage(undefined)
    setGooglePending(true)
    try {
      await unlinkGoogle({ password: unlinkPassword })
      await queryClient.invalidateQueries({ queryKey: accountKeys.me() })
      if (!isMounted()) return
      setUnlinkPassword('')
      setGoogleMessage('Google account disconnected.')
    } catch (caught) {
      if (!isMounted()) return
      setGoogleError(asApiError(caught))
    } finally {
      if (isMounted()) setGooglePending(false)
    }
  }

  if (loadError) {
    return (
      <div className="space-y-4">
        <h1 className="text-xl font-semibold">Account settings</h1>
        <ErrorNotice error={loadError} onRetry={() => void refetch()} />
      </div>
    )
  }

  if (!account) {
    return (
      <div className="space-y-4">
        <h1 className="text-xl font-semibold">Account settings</h1>
        <PageSkeleton />
      </div>
    )
  }

  return (
    <div className="space-y-8">
      <div>
        <h1 className="text-xl font-semibold">Account settings</h1>
        <dl className="mt-4 grid grid-cols-1 gap-2 rounded border border-line p-4 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-ink-muted">Username</dt>
            <dd className="font-medium">{account.name}</dd>
          </div>
          <div>
            <dt className="text-ink-muted">Email</dt>
            <dd className="font-medium">{account.email}</dd>
          </div>
          <div>
            <dt className="text-ink-muted">Password sign-in</dt>
            <dd>{account.hasPassword ? 'Enabled' : 'Not set'}</dd>
          </div>
          <div>
            <dt className="text-ink-muted">Google sign-in</dt>
            <dd>{account.hasGoogle ? 'Connected' : 'Not connected'}</dd>
          </div>
        </dl>
      </div>

      <section className="space-y-3 border-t border-line pt-6">
        <h2 className="text-lg font-medium">Change username</h2>
        {nameError && <ErrorNotice error={nameError} />}
        {nameMessage && <p className="text-sm text-success-text">{nameMessage}</p>}
        <form className="max-w-sm space-y-3" onSubmit={handleUsernameSubmit} noValidate>
          <div>
            <label className="block text-sm">
              New username
              <input
                type="text"
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                value={name}
                onChange={(event) => setNameDraft(event.target.value)}
                aria-invalid={nameValidationError !== undefined}
                aria-describedby="username-help"
                className={inputClass}
              />
            </label>
            <p id="username-help" className={`mt-1 text-xs ${nameValidationError ? 'text-danger-text' : 'text-ink-muted'}`}>
              {nameValidationError ??
                `${MIN_USERNAME_LENGTH} to ${MAX_USERNAME_LENGTH} lowercase letters, digits, "-" or "_", starting and ending with a letter or a digit.`}
            </p>
          </div>
          <button type="submit" disabled={namePending} className={primaryButtonClass}>
            Save username
          </button>
        </form>
      </section>

      <section className="space-y-3 border-t border-line pt-6">
        <h2 className="text-lg font-medium">Change email</h2>
        {emailError && <ErrorNotice error={emailError} />}
        {emailMessage && <p className="text-sm text-success-text">{emailMessage}</p>}
        <form className="max-w-sm space-y-3" onSubmit={handleEmailChangeSubmit}>
          <label className="block text-sm">
            New email
            <input
              type="email"
              required
              value={newEmail}
              onChange={(event) => setNewEmail(event.target.value)}
              className={inputClass}
            />
          </label>
          {account.hasPassword && (
            <label className="block text-sm">
              Current password
              <input
                type="password"
                autoComplete="current-password"
                required
                value={emailPassword}
                onChange={(event) => setEmailPassword(event.target.value)}
                className={inputClass}
              />
            </label>
          )}
          <div className="flex items-center gap-4">
            <button type="submit" disabled={emailPending} className={primaryButtonClass}>
              Request email change
            </button>
            <Link to="/settings/email/confirm" className="text-sm underline">
              Have a token?
            </Link>
          </div>
        </form>
      </section>

      <section className="space-y-3 border-t border-line pt-6">
        <h2 className="text-lg font-medium">{account.hasPassword ? 'Change password' : 'Set password'}</h2>
        {passwordError && <ErrorNotice error={passwordError} />}
        {passwordMessage && <p className="text-sm text-success-text">{passwordMessage}</p>}
        <form className="max-w-sm space-y-3" onSubmit={handlePasswordSubmit} noValidate>
          {account.hasPassword && (
            <label className="block text-sm">
              Current password
              <input
                type="password"
                autoComplete="current-password"
                required
                value={currentPassword}
                onChange={(event) => setCurrentPassword(event.target.value)}
                className={inputClass}
              />
            </label>
          )}
          <div>
            <label className="block text-sm">
              New password
              <input
                type="password"
                autoComplete="new-password"
                required
                value={newPassword}
                onChange={(event) => setNewPassword(event.target.value)}
                aria-invalid={newPasswordValidationError !== undefined}
                aria-describedby="new-password-help"
                className={inputClass}
              />
            </label>
            {newPasswordValidationError && (
              <p id="new-password-help" className="mt-1 text-xs text-danger-text">
                {newPasswordValidationError}
              </p>
            )}
          </div>
          <div>
            <label className="block text-sm">
              Confirm new password
              <input
                type="password"
                autoComplete="new-password"
                required
                value={confirmNewPassword}
                onChange={(event) => setConfirmNewPassword(event.target.value)}
                aria-invalid={confirmPasswordValidationError !== undefined}
                aria-describedby="confirm-password-help"
                className={inputClass}
              />
            </label>
            {confirmPasswordValidationError && (
              <p id="confirm-password-help" className="mt-1 text-xs text-danger-text">
                {confirmPasswordValidationError}
              </p>
            )}
          </div>
          <button type="submit" disabled={passwordPending} className={primaryButtonClass}>
            {account.hasPassword ? 'Change password' : 'Set password'}
          </button>
        </form>
      </section>

      <section className="space-y-3 border-t border-line pt-6">
        <h2 className="text-lg font-medium">Google sign-in</h2>
        {googleError && <ErrorNotice error={googleError} />}
        {googleMessage && <p className="text-sm text-success-text">{googleMessage}</p>}
        {account.hasGoogle ? (
          account.hasPassword ? (
            <form className="max-w-sm space-y-3" onSubmit={handleGoogleUnlinkSubmit}>
              <label className="block text-sm">
                Current password
                <input
                  type="password"
                  autoComplete="current-password"
                  required
                  value={unlinkPassword}
                  onChange={(event) => setUnlinkPassword(event.target.value)}
                  className={inputClass}
                />
              </label>
              <button type="submit" disabled={googlePending} className={dangerButtonClass}>
                Disconnect Google
              </button>
            </form>
          ) : (
            <div className="space-y-2">
              <p className="text-sm text-ink-muted">
                Set a password before disconnecting your Google account so you do not lose access.
              </p>
              <button type="button" disabled className={dangerButtonClass}>
                Disconnect Google
              </button>
            </div>
          )
        ) : (
          <div className="max-w-sm">
            <GoogleAuthButton
              label="Connect Google account"
              from="/settings"
              mode="link"
              fullWidth={false}
              disabled={googlePending}
              onPendingChange={setGooglePending}
              onError={setGoogleError}
            />
          </div>
        )}
      </section>

      <ActiveSessionsSection />

      <BookmarkDataSection />

      <BookmarkletSection />

      <ApiTokensSection />

      <section className="space-y-3 rounded border border-danger-line p-4">
        <h2 className="text-lg font-medium text-danger-text">Delete account</h2>
        <p className="text-sm text-ink-muted">
          This permanently deletes your account, bookmarks, and active sessions. This action cannot be undone.
        </p>
        {deleteError && <ErrorNotice error={deleteError} />}
        <form className="max-w-sm space-y-3" onSubmit={handleDeleteSubmit}>
          {account.hasPassword ? (
            <label className="block text-sm">
              Current password
              <input
                type="password"
                autoComplete="current-password"
                required
                value={deletePassword}
                onChange={(event) => setDeletePassword(event.target.value)}
                className={inputClass}
              />
            </label>
          ) : (
            <label className="block text-sm">
              Type your username ({account.name}) to confirm
              <input
                type="text"
                required
                value={confirmName}
                onChange={(event) => setConfirmName(event.target.value)}
                className={inputClass}
              />
            </label>
          )}
          <button type="submit" disabled={deletePending} className={dangerButtonClass}>
            Delete account
          </button>
        </form>
      </section>
    </div>
  )
}
