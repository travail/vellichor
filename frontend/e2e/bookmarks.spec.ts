import { expect, test } from '@playwright/test'
import { createBookmarkViaApi, deleteBookmarkViaApi, E2E_USER_NAME, signIn } from './helpers'

test('bookmark lifecycle: edit, tag autocomplete, search, public page, export, and delete', async ({
  page,
  request,
}) => {
  const publicURL = 'https://example.com/e2e-public-lifecycle'
  const privateURL = 'https://example.com/e2e-private-lifecycle'
  const publicTag = 'e2e-pub-tag'
  const privateTag = 'e2e-priv-tag'
  const customTitle = 'E2E Updated Title'
  const customDescription = 'E2E updated description text'
  const privateNote = 'E2E secret memo must stay private'

  // Unauthenticated export must be rejected with 401.
  const unauthExport = await request.get('/api/bookmarks/export')
  expect(unauthExport.status()).toBe(401)

  await signIn(page)

  let privateId: string | undefined
  try {
    // Create a private bookmark via API to verify public-page isolation and search.
    const createdPrivate = await createBookmarkViaApi(page, {
      url: privateURL,
      tags: [privateTag],
      note: privateNote,
      isPublic: false,
    })
    privateId = createdPrivate.id

    // Create a bookmark via UI.
    await page.getByRole('link', { name: 'Add bookmark' }).click()
    await expect(page.getByRole('heading', { name: 'New bookmark' })).toBeVisible()
    await page.getByLabel('URL', { exact: true }).fill(publicURL)
    const tagsInput = page.getByLabel('Tags', { exact: true })
    await tagsInput.fill(publicTag)
    await tagsInput.press('Enter')
    await tagsInput.press('Escape')
    await page.getByRole('combobox', { name: 'Rating' }).selectOption('3')
    await page.getByLabel('Memo (only you can see it)').fill('initial memo')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page).toHaveURL(/\/$/)
    await expect(page.getByRole('link', { name: publicURL, exact: true })).toBeVisible()

    // Navigate to edit page and update fields.
    await page.getByRole('link', { name: `Edit ${publicURL}` }).click()
    await expect(page.getByRole('heading', { name: 'Edit bookmark' })).toBeVisible()
    await page.getByRole('textbox', { name: /^Title/ }).fill(customTitle)
    await page.getByRole('textbox', { name: /^Description/ }).fill(customDescription)
    await page.getByRole('combobox', { name: 'Rating' }).selectOption('5')
    await page.getByLabel('Memo (only you can see it)').fill(privateNote)
    await page.getByLabel('Public', { exact: true }).check()
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await expect(page).toHaveURL(/\/$/)
    await expect(page.getByRole('link', { name: customTitle, exact: true })).toBeVisible()

    // Tag autocomplete suggestion and filtering.
    const tagFilter = page.getByRole('combobox', { name: 'Tags' })
    await tagFilter.fill('e2e-pub')
    const option = page.getByRole('option', { name: publicTag, exact: true })
    await expect(option).toBeVisible()
    await option.click()
    await expect(page.getByRole('link', { name: customTitle, exact: true })).toBeVisible()
    await expect(page.getByRole('link', { name: privateURL, exact: true })).toHaveCount(0)

    // Clear filters.
    await page.getByRole('button', { name: 'Clear', exact: true }).click()

    // Keyword search (debounced by 400ms).
    const searchInput = page.getByLabel('Search title, description, URL and note')
    await searchInput.fill('e2e-no-such-match-xyz')
    await expect(page.getByText('No bookmarks match.')).toBeVisible()
    await searchInput.fill('E2E Updated Title')
    await expect(page.getByRole('link', { name: customTitle, exact: true })).toBeVisible()
    await expect(page.getByRole('link', { name: privateURL, exact: true })).toHaveCount(0)

    // Export API returns Netscape HTML with registered URLs.
    const exportRes = await page.request.get('/api/bookmarks/export')
    expect(exportRes.status()).toBe(200)
    expect(exportRes.headers()['content-disposition']).toBe('attachment; filename="vellichor-bookmarks.html"')
    const exportBody = await exportRes.text()
    expect(exportBody).toContain('<!DOCTYPE NETSCAPE-Bookmark-file-1>')
    expect(exportBody).toContain(publicURL)
    expect(exportBody).toContain(privateURL)

    // Public profile page shows only public bookmarks and omits private notes.
    await page.goto(`/@${E2E_USER_NAME}`)
    await expect(page.getByRole('heading', { name: `Public bookmarks of @${E2E_USER_NAME}` })).toBeVisible()
    await expect(page.getByRole('link', { name: customTitle, exact: true })).toBeVisible()
    await expect(page.getByRole('link', { name: privateURL, exact: true })).toHaveCount(0)
    await expect(page.getByText(privateNote)).toHaveCount(0)

    // Delete the public bookmark via the two-step alertdialog flow.
    await page.goto('/')
    await page.getByRole('link', { name: `Edit ${customTitle}` }).click()
    await expect(page.getByRole('heading', { name: 'Edit bookmark' })).toBeVisible()
    await page.getByRole('button', { name: 'Delete', exact: true }).click()
    const dialog = page.getByRole('alertdialog')
    await expect(dialog).toBeVisible()
    await dialog.getByRole('button', { name: 'Delete bookmark', exact: true }).click()
    await expect(page).toHaveURL(/\/$/)
    await expect(page.getByRole('link', { name: customTitle, exact: true })).toHaveCount(0)
  } finally {
    if (privateId) {
      await deleteBookmarkViaApi(page, privateId)
    }
  }
})
