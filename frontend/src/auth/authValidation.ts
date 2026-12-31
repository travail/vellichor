// Shared username and password validation rules matching ValidateUsername and
// ValidatePassword in the backend.

// The length rules of ValidatePassword in the backend. The minimum counts
// characters (code points), the maximum bytes.
export const MIN_PASSWORD_LENGTH = 12
export const MAX_PASSWORD_BYTES = 72

// The length rules of ValidateUsername in the backend.
export const MIN_USERNAME_LENGTH = 3
export const MAX_USERNAME_LENGTH = 30

// The character and length rules of ValidateUsername in the backend. Reserved
// names are left to the backend, which says why it rejects them.
export function usernameProblem(name: string): string | undefined {
  if (!/^[a-z0-9_-]*$/.test(name)) return 'Use only lowercase letters, digits, "-" and "_".'
  if (name.length < MIN_USERNAME_LENGTH || name.length > MAX_USERNAME_LENGTH) {
    return `Use ${MIN_USERNAME_LENGTH} to ${MAX_USERNAME_LENGTH} characters.`
  }
  if (!/^[a-z0-9](.*[a-z0-9])?$/.test(name)) return 'Start and end with a letter or a digit.'
}

export function passwordTooLong(password: string): string | undefined {
  if (new TextEncoder().encode(password).length > MAX_PASSWORD_BYTES) {
    return `Use at most ${MAX_PASSWORD_BYTES} bytes (${MAX_PASSWORD_BYTES} letters or digits, fewer for other characters).`
  }
}

export function passwordProblem(password: string): string | undefined {
  if (!password) return 'Enter a password.'
  // Spreading counts code points, where length would count UTF-16 units.
  if ([...password].length < MIN_PASSWORD_LENGTH) return `Use at least ${MIN_PASSWORD_LENGTH} characters.`
  return passwordTooLong(password)
}
