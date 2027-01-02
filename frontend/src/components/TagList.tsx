import type { Schemas } from '../api/client'

export function TagList({
  tags,
  onTagClick,
}: {
  tags: Schemas['Tag'][]
  onTagClick?: (tagName: string) => void
}) {
  if (tags.length === 0) return null
  return (
    <ul aria-label="Tags" className="flex flex-wrap gap-2">
      {tags.map((tag) => (
        <li key={tag.id}>
          {onTagClick ? (
            <button
              type="button"
              onClick={() => onTagClick(tag.name)}
              className="rounded bg-surface-muted px-2 py-0.5 text-xs break-all text-ink-secondary hover:bg-line hover:text-ink"
            >
              {tag.name}
            </button>
          ) : (
            <span className="inline-block rounded bg-surface-muted px-2 py-0.5 text-xs break-all text-ink-secondary">
              {tag.name}
            </span>
          )}
        </li>
      ))}
    </ul>
  )
}
