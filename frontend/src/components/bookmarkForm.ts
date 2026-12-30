// What the forms that create and update a bookmark share. The fields are in
// BookmarkFields.tsx.
import type { BookmarkInput } from '../api/bookmarks'

// The limits of the backend. Both length limits count Unicode code points, not UTF-16 code units.
export const MAX_TAG_LENGTH = 100
export const MAX_TAGS_PER_BOOKMARK = 50
export const MAX_NOTE_LENGTH = 2000

export type BookmarkFieldValues = Omit<BookmarkInput, 'url'>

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

// The generated request validation of the backend answers without a message
// that can be shown, so what it rejects is checked here first.
export function validateBookmarkFields({ tags, note }: BookmarkFieldValues): string | undefined {
  if (tags) {
    if (tags.length > MAX_TAGS_PER_BOOKMARK) {
      return `At most ${MAX_TAGS_PER_BOOKMARK} tags are allowed.`
    }
    for (const tag of tags) {
      const tagError = validateTagName(tag)
      if (tagError) return tagError
    }
  }
  if (note && [...note].length > MAX_NOTE_LENGTH) {
    return `The memo must be at most ${MAX_NOTE_LENGTH} characters.`
  }
}
