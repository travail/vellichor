import { expect, test } from '@playwright/test'

const email = process.env.E2E_USER_EMAIL ?? 'e2e-user@example.com'
const password = process.env.E2E_USER_PASSWORD ?? 'e2e-password-1234'

test('health probes respond with X-Request-ID', async ({ request }) => {
  for (const path of ['/healthz', '/readyz']) {
    const res = await request.get(path)
    expect(res.status()).toBe(200)
    expect(res.headers()['x-request-id']).toBeTruthy()
    await expect(res.json()).resolves.toEqual({ status: 'ok' })
  }
})

test('API errors follow the unified Error schema', async ({ request }) => {
  const unauth = await request.get('/api/users/me')
  expect(unauth.status()).toBe(401)
  const unauthHeaderID = unauth.headers()['x-request-id']
  expect(unauthHeaderID).toBeTruthy()
  const unauthBody = (await unauth.json()) as Record<string, unknown>
  expect(unauthBody).toMatchObject({
    code: 'unauthorized',
    message: 'unauthorized',
    requestId: unauthHeaderID,
  })
  expect(unauthBody).not.toHaveProperty('error_message')

  const invalid = await request.post('/api/signup', {
    data: { email: 'not-an-email' },
  })
  expect(invalid.status()).toBe(400)
  const invalidHeaderID = invalid.headers()['x-request-id']
  expect(invalidHeaderID).toBeTruthy()
  const invalidBody = (await invalid.json()) as Record<string, unknown>
  expect(invalidBody).toMatchObject({
    code: 'invalid_request',
    requestId: invalidHeaderID,
  })
  expect(typeof invalidBody.message).toBe('string')
  expect(invalidBody).not.toHaveProperty('error_message')
})

test('sign-in error handling, sign-in, and bookmark creation', async ({ page }) => {
  const bookmarkURL = 'http://127.0.0.1:1/e2e-bookmark'

  await page.goto('/signin')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('wrong-password-123')
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('alert')).toBeVisible()

  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).toHaveURL(/\/$/)

  await page.getByRole('link', { name: 'Add bookmark' }).click()
  await expect(page.getByRole('heading', { name: 'New bookmark' })).toBeVisible()
  const urlInput = page.getByLabel('URL', { exact: true })
  await urlInput.fill(bookmarkURL)
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole('link', { name: bookmarkURL, exact: true })).toBeVisible()
})
