import { useState } from 'react'

/**
 * Renders a 16x16 bookmark favicon and hides it if loading fails for the current URL.
 */
export function BookmarkFavicon({ url }: { url?: string | null }) {
  const [failedUrl, setFailedUrl] = useState<string>()
  if (!url || failedUrl === url) return null

  return (
    <img
      src={url}
      alt=""
      width={16}
      height={16}
      loading="lazy"
      referrerPolicy="no-referrer"
      onError={() => setFailedUrl(url)}
      className="mt-1 h-4 w-4 shrink-0"
    />
  )
}
