const MAX_RATE = 5

/** Shows a rating from 1 to 5 as stars, and nothing for an unrated item. */
export function Rating({ rate }: { rate: number | null | undefined }) {
  if (rate == null) return null
  return (
    <span role="img" aria-label={`Rated ${rate} out of ${MAX_RATE}`} className="text-amber-500">
      {'★'.repeat(rate)}
      {'☆'.repeat(MAX_RATE - rate)}
    </span>
  )
}
