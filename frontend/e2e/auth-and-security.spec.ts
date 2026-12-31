import { expect, test } from '@playwright/test'
import { E2E_USER_NAME, signIn } from './helpers'

test('401 triggers transparent refresh retry and keeps session alive', async ({ page, context }) => {
  await signIn(page)

  // Drop only the access cookie (Path: /api) while keeping vellichor_refresh (Path: /api/auth).
  await context.clearCookies({ name: 'vellichor_access' })

  const unauthPromise = page.waitForResponse(
    (res) => res.url().includes('/api/users/me') && res.status() === 401,
  )
  const refreshPromise = page.waitForResponse(
    (res) => res.url().includes('/api/auth/refresh') && res.status() === 200,
  )
  const retryPromise = page.waitForResponse(
    (res) => res.url().includes('/api/users/me') && res.status() === 200,
  )

  await page.reload()
  await Promise.all([unauthPromise, refreshPromise, retryPromise])
  await expect(page.getByRole('heading', { name: 'Bookmarks' })).toBeVisible()
})

test('account settings can update username and restore original value', async ({ page }) => {
  const temporaryName = `${E2E_USER_NAME}-tmp`
  await signIn(page)

  await page.goto('/settings')
  await expect(page.getByRole('heading', { name: 'Account settings' })).toBeVisible()

  try {
    await page.getByLabel('New username').fill(temporaryName)
    await page.getByRole('button', { name: 'Save username' }).click()
    await expect(page.getByText('Username updated.')).toBeVisible()

    await page.reload()
    await expect(page.getByText(temporaryName, { exact: true })).toBeVisible()
  } finally {
    await page.goto('/settings')
    await expect(page.getByRole('heading', { name: 'Account settings' })).toBeVisible()
    const input = page.getByLabel('New username')
    if ((await input.inputValue()) !== E2E_USER_NAME) {
      await input.fill(E2E_USER_NAME)
      await page.getByRole('button', { name: 'Save username' }).click()
      await expect(page.getByText('Username updated.')).toBeVisible()
    }
  }
})

test('CSRF middleware rejects cross-origin and cross-site state changes', async ({ request }) => {
  const badOrigin = await request.post('/api/bookmarks', {
    headers: { Origin: 'http://evil.example' },
    data: { url: 'https://example.com/csrf-test' },
  })
  expect(badOrigin.status()).toBe(403)
  await expect(badOrigin.json()).resolves.toMatchObject({
    code: 'csrf_forbidden',
  })

  const crossSite = await request.post('/api/bookmarks', {
    headers: { 'Sec-Fetch-Site': 'cross-site' },
    data: { url: 'https://example.com/csrf-test' },
  })
  expect(crossSite.status()).toBe(403)
  await expect(crossSite.json()).resolves.toMatchObject({
    code: 'csrf_forbidden',
  })
})

test('rate limiter returns 429 with unified Error schema and Retry-After', async ({ request }) => {
  // POST /api/auth/password-reset allows 5 requests per minute and is unused by other E2E tests.
  // Using a nonexistent email avoids creating verification_tokens rows.
  let rateLimitedRes = undefined
  for (let i = 0; i < 6; i++) {
    const res = await request.post('/api/auth/password-reset', {
      data: { email: 'rate-limit@example.com' },
    })
    if (res.status() === 429) {
      rateLimitedRes = res
      break
    }
    expect(res.status()).toBeLessThan(500)
  }

  expect(rateLimitedRes, 'expected one request to hit 429 rate limit').toBeDefined()
  const headerID = rateLimitedRes!.headers()['x-request-id']
  expect(headerID).toBeTruthy()
  expect(rateLimitedRes!.headers()['retry-after']).toBeTruthy()
  await expect(rateLimitedRes!.json()).resolves.toMatchObject({
    code: 'rate_limited',
    message: 'too many requests',
    requestId: headerID,
  })
})
