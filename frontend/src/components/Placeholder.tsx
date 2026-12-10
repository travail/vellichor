/** Stands in for a page that is not built yet. */
export function Placeholder({ title }: { title: string }) {
  return (
    <>
      <h1 className="text-xl font-semibold">{title}</h1>
      <p className="mt-2 text-gray-500">This page is not built yet.</p>
    </>
  )
}
