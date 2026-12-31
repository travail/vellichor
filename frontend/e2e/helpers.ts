import AxeBuilder from '@axe-core/playwright'
import { expect, type Page } from '@playwright/test'

export const E2E_USER_EMAIL = process.env.E2E_USER_EMAIL ?? 'e2e-user@example.com'
export const E2E_USER_NAME = process.env.E2E_USER_NAME ?? 'e2e-user'
export const E2E_USER_PASSWORD = process.env.E2E_USER_PASSWORD ?? 'e2e-password-1234'

export async function signIn(page: Page, email = E2E_USER_EMAIL, password = E2E_USER_PASSWORD): Promise<void> {
  await page.goto('/signin')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole('heading', { name: 'Bookmarks' })).toBeVisible()
}

export async function expectNoA11yViolations(page: Page): Promise<void> {
  const results = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()

  const summary = results.violations.map((v) => ({
    id: v.id,
    impact: v.impact,
    help: v.help,
    nodes: v.nodes.map((n) => n.target.join(' ')),
  }))

  expect(summary, `Expected no a11y violations, found:\n${JSON.stringify(summary, null, 2)}`).toEqual([])
}

export async function createBookmarkViaApi(
  page: Page,
  input: {
    url: string
    tags?: string[]
    rate?: number
    note?: string
    isPublic?: boolean
  },
): Promise<{ id: string }> {
  const res = await page.request.post('/api/bookmarks', {
    data: {
      url: input.url,
      tags: input.tags ?? [],
      rate: input.rate,
      note: input.note,
      isPublic: input.isPublic ?? false,
    },
  })
  expect(res.status()).toBe(201)
  return (await res.json()) as { id: string }
}

export async function deleteBookmarkViaApi(page: Page, id: string): Promise<void> {
  const res = await page.request.delete(`/api/bookmarks/${id}`)
  if (res.status() !== 204 && res.status() !== 404) {
    throw new Error(`unexpected delete status ${res.status()} for bookmark ${id}`)
  }
}
