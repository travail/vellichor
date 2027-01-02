// What has to survive the round trip to Google. The backend keeps no state, so
// comparing the state that comes back with the one saved here is what binds the
// sign-in to this browser (login CSRF protection). sessionStorage keeps it in
// the tab that started the sign-in.
const KEY = 'vellichor.googleSignIn'

export type GoogleAuthMode = 'signin' | 'link'

export type PendingGoogleSignIn = {
  state: string
  /** The page to open after signing in. */
  from: string
  mode?: GoogleAuthMode
}

export function savePendingGoogleSignIn(pending: PendingGoogleSignIn): void {
  sessionStorage.setItem(KEY, JSON.stringify(pending))
}

export function readPendingGoogleSignIn(): PendingGoogleSignIn | null {
  try {
    const value = JSON.parse(sessionStorage.getItem(KEY) ?? 'null') as PendingGoogleSignIn | null
    if (typeof value?.state !== 'string' || typeof value.from !== 'string') return null
    if (value.mode === 'signin' || value.mode === 'link') {
      return { state: value.state, from: value.from, mode: value.mode }
    }
    return { state: value.state, from: value.from }
  } catch {
    return null
  }
}

export function clearPendingGoogleSignIn(): void {
  sessionStorage.removeItem(KEY)
}
