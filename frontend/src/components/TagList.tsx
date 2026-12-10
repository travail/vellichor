import type { Schemas } from '../api/client'

export function TagList({ tags }: { tags: Schemas['Tag'][] }) {
  if (tags.length === 0) return null
  return (
    <ul aria-label="Tags" className="flex flex-wrap gap-2">
      {tags.map((tag) => (
        <li key={tag.id} className="rounded bg-gray-100 px-2 py-0.5 text-xs break-all text-gray-700">
          {tag.name}
        </li>
      ))}
    </ul>
  )
}
