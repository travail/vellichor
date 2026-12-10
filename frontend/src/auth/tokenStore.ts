// The JWT is kept in localStorage so that a reload or another tab stays signed
// in. The backend has no cookie session, so a script injected into the page
// could read it.
const KEY = 'vellichor.token'

const listeners = new Set<() => void>()

function notify() {
  for (const listener of listeners) listener()
}

export function getToken(): string | null {
  return localStorage.getItem(KEY)
}

export function setToken(token: string): void {
  localStorage.setItem(KEY, token)
  notify()
}

export function clearToken(): void {
  localStorage.removeItem(KEY)
  notify()
}

/** Calls listener when the token changes, in this tab or in another one. */
export function subscribeToken(listener: () => void): () => void {
  listeners.add(listener)
  window.addEventListener('storage', listener)
  return () => {
    listeners.delete(listener)
    window.removeEventListener('storage', listener)
  }
}
