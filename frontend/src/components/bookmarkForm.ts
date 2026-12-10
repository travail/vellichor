// What the forms that create and update a bookmark share. The fields are in
// BookmarkFields.tsx.
import type { BookmarkInput } from '../api/bookmarks'
import { ApiError } from '../api/client'

// The limits of the backend. Both count characters, not UTF-16 code units.
const MAX_TAG_LENGTH = 100
const MAX_NOTE_LENGTH = 2000

export type BookmarkFieldValues = Omit<BookmarkInput, 'url'>

export function readBookmarkFields(data: FormData): BookmarkFieldValues {
  const text = (name: string) => String(data.get(name) ?? '').trim()
  const rate = text('rate')
  return {
    tags: text('tags')
      .split(',')
      .map((tag) => tag.trim())
      .filter(Boolean),
    rate: rate ? Number(rate) : null,
    note: text('note') || null,
    isPublic: data.has('isPublic'),
  }
}

// The generated request validation of the backend answers without a message
// that can be shown, so what it rejects is checked here first.
export function validateBookmarkFields({ tags, note }: BookmarkFieldValues): string | undefined {
  if (tags?.some((tag) => [...tag].length > MAX_TAG_LENGTH))
    return `Each tag must be at most ${MAX_TAG_LENGTH} characters.`
  if (note && [...note].length > MAX_NOTE_LENGTH) return `The memo must be at most ${MAX_NOTE_LENGTH} characters.`
}

export function toFormError(error: unknown): ApiError {
  if (!(error instanceof ApiError)) return new ApiError(0, 'Cannot read the response', String(error))
  // detail is set only by the generated validation, whose message is generic.
  if (error.status === 400 && error.detail) return new ApiError(400, 'The server rejected the input.')
  return error
}
