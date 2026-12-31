/** Reports whether value parses as an absolute http:// or https:// URL. */
export function isWebURL(value: string): boolean {
  try {
    const { protocol } = new URL(value)
    return protocol === 'http:' || protocol === 'https:'
  } catch {
    return false
  }
}
