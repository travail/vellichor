import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { asApiError } from '../api/asApiError'
import { deleteAccount, getMyAccount, requestEmailChange, updateUsername, type Account } from '../api/account'
import { ApiError } from '../api/client'
import { useAuth } from '../auth/auth-context'
import { ErrorNotice } from '../components/ErrorNotice'

const inputClass = 'mt-1 w-full rounded border border-gray-300 px-3 py-2'
const buttonClass = 'rounded bg-gray-900 px-4 py-2 text-sm text-white hover:bg-gray-700 disabled:opacity-50'

export function AccountSettingsPage() {
  const { updateUser, clearSession } = useAuth()
  const navigate = useNavigate()

  const [account, setAccount] = useState<Account>()
  const [loadError, setLoadError] = useState<ApiError>()

  const [name, setName] = useState('')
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

  useEffect(() => {
    const controller = new AbortController()
    getMyAccount(controller.signal)
      .then((loaded) => {
        if (controller.signal.aborted) return
        setAccount(loaded)
        setName(loaded.name)
      })
      .catch((caught: unknown) => {
        if (controller.signal.aborted) return
        setLoadError(asApiError(caught))
      })
    return () => controller.abort()
  }, [])

  async function handleUsernameSubmit(event: FormEvent) {
    event.preventDefault()
    setNameError(undefined)
    setNameMessage(undefined)
    setNamePending(true)
    try {
      const updated = await updateUsername({ name })
      updateUser(updated)
      setAccount((prev) => (prev ? { ...prev, name: updated.name, updatedAt: updated.updatedAt } : prev))
      setNameMessage('Username updated.')
    } catch (caught) {
      setNameError(asApiError(caught))
    } finally {
      setNamePending(false)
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
      setNewEmail('')
      setEmailPassword('')
      setEmailMessage('Request accepted. Email delivery is not configured yet, so no email was sent.')
    } catch (caught) {
      setEmailError(asApiError(caught))
    } finally {
      setEmailPending(false)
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
      void navigate('/signin', { replace: true })
    } catch (caught) {
      setDeleteError(asApiError(caught))
      setDeletePending(false)
    }
  }

  if (loadError) {
    return (
      <div className="space-y-4">
        <h1 className="text-xl font-semibold">Account settings</h1>
        <ErrorNotice error={loadError} />
      </div>
    )
  }

  if (!account) {
    return (
      <div className="space-y-4">
        <h1 className="text-xl font-semibold">Account settings</h1>
        <p className="text-sm text-gray-600">Loading account...</p>
      </div>
    )
  }

  return (
    <div className="space-y-8">
      <div>
        <h1 className="text-xl font-semibold">Account settings</h1>
        <dl className="mt-4 grid grid-cols-1 gap-2 rounded border border-gray-200 p-4 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-gray-500">Username</dt>
            <dd className="font-medium">{account.name}</dd>
          </div>
          <div>
            <dt className="text-gray-500">Email</dt>
            <dd className="font-medium">{account.email}</dd>
          </div>
          <div>
            <dt className="text-gray-500">Password sign-in</dt>
            <dd>{account.hasPassword ? 'Enabled' : 'Not set'}</dd>
          </div>
          <div>
            <dt className="text-gray-500">Google sign-in</dt>
            <dd>{account.hasGoogle ? 'Connected' : 'Not connected'}</dd>
          </div>
        </dl>
      </div>

      <section className="space-y-3 border-t border-gray-200 pt-6">
        <h2 className="text-lg font-medium">Change username</h2>
        {nameError && <ErrorNotice error={nameError} />}
        {nameMessage && <p className="text-sm text-green-700">{nameMessage}</p>}
        <form className="max-w-sm space-y-3" onSubmit={handleUsernameSubmit}>
          <label className="block text-sm">
            New username
            <input
              type="text"
              required
              minLength={3}
              maxLength={30}
              value={name}
              onChange={(event) => setName(event.target.value)}
              className={inputClass}
            />
          </label>
          <button type="submit" disabled={namePending} className={buttonClass}>
            Save username
          </button>
        </form>
      </section>

      <section className="space-y-3 border-t border-gray-200 pt-6">
        <h2 className="text-lg font-medium">Change email</h2>
        {emailError && <ErrorNotice error={emailError} />}
        {emailMessage && <p className="text-sm text-green-700">{emailMessage}</p>}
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
            <button type="submit" disabled={emailPending} className={buttonClass}>
              Request email change
            </button>
            <Link to="/settings/email/confirm" className="text-sm underline">
              Have a token?
            </Link>
          </div>
        </form>
      </section>

      <section className="space-y-3 rounded border border-red-200 p-4">
        <h2 className="text-lg font-medium text-red-700">Delete account</h2>
        <p className="text-sm text-gray-600">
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
          <button
            type="submit"
            disabled={deletePending}
            className="rounded bg-red-700 px-4 py-2 text-sm text-white hover:bg-red-800 disabled:opacity-50"
          >
            Delete account
          </button>
        </form>
      </section>
    </div>
  )
}
