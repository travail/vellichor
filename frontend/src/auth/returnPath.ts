/**
 * The page to open after signing in: from if it is a path within the app, "/"
 * otherwise. URL parsing reads "\" as "/" and drops tabs and line breaks, so
 * "/\host" names another site just as "//host" does.
 */
export function returnPath(from: string | undefined): string {
  return from && /^\/(?![/\\])/.test(from) && !/[\t\n\r]/.test(from) ? from : '/'
}
