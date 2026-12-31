export function buildBookmarkletCode(origin: string): string {
  const base = JSON.stringify(`${origin}/bookmarks/new?url=`)
  return `javascript:void(window.open(${base}+encodeURIComponent(location.href)+"&title="+encodeURIComponent(document.title),"_blank","noopener"))`
}
