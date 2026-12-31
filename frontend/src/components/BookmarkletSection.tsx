import { useState } from 'react'
import { useIsMounted } from '../auth/useIsMounted'
import { buildBookmarkletCode } from './bookmarklet'
import { secondaryButtonClass } from './ui'

export function BookmarkletSection() {
  const isMounted = useIsMounted()
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>('idle')
  const code = buildBookmarkletCode(window.location.origin)

  async function handleCopy() {
    try {
      await navigator.clipboard.writeText(code)
      if (isMounted()) setCopyState('copied')
    } catch {
      if (isMounted()) setCopyState('failed')
    }
  }

  return (
    <section className="space-y-3 border-t border-line pt-6" aria-labelledby="bookmarklet-heading">
      <div>
        <h2 id="bookmarklet-heading" className="text-lg font-medium">
          Quick save (bookmarklet)
        </h2>
        <p className="mt-1 text-sm text-ink-muted">
          Copy the code below, create a new bookmark in your browser, and paste it as the URL.
          Clicking that bookmark on any page opens the save form with the current URL and title filled in.
        </p>
      </div>
      <div className="space-y-2">
        <label className="block text-sm">
          Bookmarklet code
          <textarea
            readOnly
            rows={3}
            value={code}
            onFocus={(event) => event.currentTarget.select()}
            className="mt-1 block w-full rounded border border-line bg-surface-muted px-3 py-2 font-mono text-xs text-ink"
          />
        </label>
        <div className="flex items-center gap-3">
          <button type="button" onClick={() => void handleCopy()} className={secondaryButtonClass}>
            Copy bookmarklet
          </button>
          {copyState === 'copied' && (
            <span role="status" className="text-xs text-success-text">
              Copied.
            </span>
          )}
          {copyState === 'failed' && (
            <span role="alert" className="text-xs text-danger-text">
              Could not copy automatically. Select the code above and copy it manually.
            </span>
          )}
        </div>
      </div>
    </section>
  )
}
