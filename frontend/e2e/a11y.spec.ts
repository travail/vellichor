import { expect, test } from '@playwright/test'
import {
  createBookmarkViaApi,
  deleteBookmarkViaApi,
  E2E_USER_NAME,
  expectNoA11yViolations,
  signIn,
} from './helpers'

test('public auth pages have no WCAG A/AA axe violations', async ({ page }) => {
  await page.goto('/signin')
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
  await expectNoA11yViolations(page)

  await page.goto('/signup')
  await expect(page.getByRole('heading', { name: 'Sign up' })).toBeVisible()
  await expectNoA11yViolations(page)
})

test('authenticated pages and public profile have no WCAG A/AA axe violations', async ({ page }) => {
  await signIn(page)

  const created = await createBookmarkViaApi(page, {
    url: 'https://example.com/e2e-a11y-check',
    tags: ['e2e-a11y'],
    isPublic: true,
  })

  try {
    await page.goto('/')
    await expect(page.getByRole('heading', { name: 'Bookmarks' })).toBeVisible()
    await expectNoA11yViolations(page)

    await page.goto('/bookmarks/new')
    await expect(page.getByRole('heading', { name: 'New bookmark' })).toBeVisible()
    await expectNoA11yViolations(page)

    await page.goto(`/bookmarks/${created.id}`)
    await expect(page.getByRole('heading', { name: 'Edit bookmark' })).toBeVisible()
    await expectNoA11yViolations(page)

    await page.goto('/settings')
    await expect(page.getByRole('heading', { name: 'Account settings' })).toBeVisible()
    await expectNoA11yViolations(page)

    await page.goto(`/@${E2E_USER_NAME}`)
    await expect(page.getByRole('heading', { name: `Public bookmarks of @${E2E_USER_NAME}` })).toBeVisible()
    await expectNoA11yViolations(page)
  } finally {
    await deleteBookmarkViaApi(page, created.id)
  }
})
