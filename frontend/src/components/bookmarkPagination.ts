export const PAGE_SIZE = 20

// Anything but a positive integer of a sane size is the first page.
export function parsePage(value: string | null): number {
  return value && /^[1-9]\d{0,8}$/.test(value) ? Number(value) : 1
}
