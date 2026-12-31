import type { Schemas } from '../api/client'

export function TagList({ tags }: { tags: Schemas['Tag'][] }) {
  if (tags.length === 0) return null
  return (
    <ul aria-label="Tags" className="flex flex-wrap gap-2">
      {tags.map((tag) => (
        <li key={tag.id} className="rounded bg-surface-muted px-2 py-0.5 text-xs break-all text-ink-secondary">
          {tag.name}
        </li>
      ))}
    </ul>
  )
}
