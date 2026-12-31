// What the forms that create and update a bookmark share. The fields are in
// BookmarkFields.tsx.
import type { BookmarkInput } from '../api/bookmarks'

// The limits of the backend. Both length limits count Unicode code points, not UTF-16 code units.
export const MAX_TAG_LENGTH = 100
export const MAX_TAGS_PER_BOOKMARK = 50
export const MAX_NOTE_LENGTH = 2000
export const MAX_CUSTOM_TITLE_LENGTH = 255
export const MAX_CUSTOM_DESCRIPTION_LENGTH = 1000

export type BookmarkFieldValues = Omit<BookmarkInput, 'url'>
export type BookmarkFieldErrorKey = 'url' | 'customTitle' | 'customDescription' | 'tags' | 'note'
export type BookmarkFieldErrors = Partial<Record<BookmarkFieldErrorKey, string>>

/** Returns true when value contains a C0/C1/DEL control character (code point check avoids no-control-regex). */
export function hasControlCharacter(value: string): boolean {
  for (const ch of value) {
    const code = ch.codePointAt(0)
    if (code !== undefined && (code <= 0x1f || (code >= 0x7f && code <= 0x9f))) {
      return true
    }
  }
  return false
}

/** Returns true when value contains a control character other than newline, carriage return, or tab. */
export function hasDisallowedMultilineControlCharacter(value: string): boolean {
  for (const ch of value) {
    const code = ch.codePointAt(0)
    if (
      code !== undefined &&
      code !== 0x09 &&
      code !== 0x0a &&
      code !== 0x0d &&
      (code <= 0x1f || (code >= 0x7f && code <= 0x9f))
    ) {
      return true
    }
  }
  return false
}

/** Validates customTitle against backend rules. */
export function validateCustomTitle(title: string | null | undefined): string | undefined {
  if (!title) return undefined
  if ([...title].length > MAX_CUSTOM_TITLE_LENGTH) {
    return `The title must be at most ${MAX_CUSTOM_TITLE_LENGTH} characters.`
  }
  if (hasControlCharacter(title)) {
    return 'The title must not contain control characters.'
  }
  return undefined
}

/** Validates customDescription against backend rules (allows newlines and tabs). */
export function validateCustomDescription(description: string | null | undefined): string | undefined {
  if (!description) return undefined
  if ([...description].length > MAX_CUSTOM_DESCRIPTION_LENGTH) {
    return `The description must be at most ${MAX_CUSTOM_DESCRIPTION_LENGTH} characters.`
  }
  if (hasDisallowedMultilineControlCharacter(description)) {
    return 'The description must not contain control characters.'
  }
  return undefined
}

/** Validates a single tag name against the backend rules. */
export function validateTagName(tag: string): string | undefined {
  if ([...tag].length > MAX_TAG_LENGTH) {
    return `Each tag must be at most ${MAX_TAG_LENGTH} characters.`
  }
  if (hasControlCharacter(tag)) {
    return 'Tags must not contain control characters.'
  }
  return undefined
}

/** Merges a trimmed uncommitted draft tag into tags without duplicating existing ones. */
export function mergeDraftTag(tags: string[], draft: string): string[] {
  const trimmed = draft.trim()
  if (!trimmed || tags.includes(trimmed)) return tags
  return [...tags, trimmed]
}

/** Reads the uncontrolled non-tag bookmark fields from a FormData instance. */
export function readBookmarkFields(data: FormData, tags: string[] = []): BookmarkFieldValues {
  const text = (name: string) => String(data.get(name) ?? '').trim()
  const rate = text('rate')
  return {
    tags,
    rate: rate ? Number(rate) : null,
    note: text('note') || null,
    isPublic: data.has('isPublic'),
  }
}

/** Validates bookmark fields and returns errors keyed by field name. */
export function validateBookmarkFieldErrors({
  tags,
  note,
  customTitle,
  customDescription,
}: BookmarkFieldValues): BookmarkFieldErrors {
  const errors: BookmarkFieldErrors = {}
  if (tags) {
    if (tags.length > MAX_TAGS_PER_BOOKMARK) {
      errors.tags = `At most ${MAX_TAGS_PER_BOOKMARK} tags are allowed.`
    } else {
      for (const tag of tags) {
        const tagError = validateTagName(tag)
        if (tagError) {
          errors.tags = tagError
          break
        }
      }
    }
  }
  if (note && [...note].length > MAX_NOTE_LENGTH) {
    errors.note = `The memo must be at most ${MAX_NOTE_LENGTH} characters.`
  }
  const titleError = validateCustomTitle(customTitle)
  if (titleError) errors.customTitle = titleError
  const descError = validateCustomDescription(customDescription)
  if (descError) errors.customDescription = descError
  return errors
}

// The generated request validation of the backend answers without a message
// that can be shown, so what it rejects is checked here first.
export function validateBookmarkFields(fields: BookmarkFieldValues): string | undefined {
  const errors = validateBookmarkFieldErrors(fields)
  return errors.tags ?? errors.note ?? errors.customTitle ?? errors.customDescription
}
