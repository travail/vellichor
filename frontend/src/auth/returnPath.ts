/**
 * The page to open after signing in: from if it is a path within the app, "/"
 * otherwise. "//host" would name another site.
 */
export function returnPath(from: string | undefined): string {
  return from?.startsWith('/') && !from.startsWith('//') ? from : '/'
}
