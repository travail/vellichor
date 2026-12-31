import { describe, expect, it } from 'vitest'
import { passwordProblem, passwordTooLong, usernameProblem } from './authValidation'

describe('usernameProblem', () => {
  it('accepts valid usernames at the length boundaries', () => {
    expect(usernameProblem('abc')).toBeUndefined()
    expect(usernameProblem('a_1-z')).toBeUndefined()
    expect(usernameProblem('a'.repeat(30))).toBeUndefined()
  })

  it('rejects disallowed characters', () => {
    expect(usernameProblem('Alice')).toBe('Use only lowercase letters, digits, "-" and "_".')
    expect(usernameProblem('a.b')).toBe('Use only lowercase letters, digits, "-" and "_".')
  })

  it('rejects usernames outside 3 to 30 characters', () => {
    expect(usernameProblem('ab')).toBe('Use 3 to 30 characters.')
    expect(usernameProblem('a'.repeat(31))).toBe('Use 3 to 30 characters.')
  })

  it('rejects usernames starting or ending with punctuation', () => {
    expect(usernameProblem('-abc')).toBe('Start and end with a letter or a digit.')
    expect(usernameProblem('abc_')).toBe('Start and end with a letter or a digit.')
  })
})

describe('passwordProblem / passwordTooLong', () => {
  it('rejects empty passwords', () => {
    expect(passwordProblem('')).toBe('Enter a password.')
  })

  it('counts Unicode code points rather than UTF-16 code units for the minimum length', () => {
    expect(passwordProblem('🔑'.repeat(11))).toBe('Use at least 12 characters.')
    expect(passwordProblem('🔑'.repeat(12))).toBeUndefined()
  })

  it('enforces the 72-byte UTF-8 maximum', () => {
    expect(passwordTooLong('a'.repeat(72))).toBeUndefined()
    expect(passwordTooLong('a'.repeat(73))).toContain('72 bytes')
    // Each emoji is 4 UTF-8 bytes: 18 * 4 = 72 bytes (valid), 19 * 4 = 76 bytes (too long).
    expect(passwordProblem('🔑'.repeat(18))).toBeUndefined()
    expect(passwordProblem('🔑'.repeat(19))).toContain('72 bytes')
  })
})
