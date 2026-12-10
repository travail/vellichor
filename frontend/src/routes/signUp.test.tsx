import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { StrictMode } from 'react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../auth/AuthProvider'
import { getToken, setToken } from '../auth/tokenStore'
import { routes } from '../router'

function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  render(
    <StrictMode>
      <AuthProvider>
        <RouterProvider router={router} />
      </AuthProvider>
    </StrictMode>,
  )
  return router
}

/** Answers by path; /users/me always succeeds. */
function stubApi(responses: Record<string, () => Response>) {
  const fetchMock = vi.fn<typeof fetch>((path) => {
    if (path === '/api/users/me') return Promise.resolve(Response.json({ id: '1', name: 'tester' }))
    const respond = responses[path as string]
    return Promise.resolve(respond ? respond() : new Response(null, { status: 404 }))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function bodiesSentTo(fetchMock: ReturnType<typeof stubApi>, path: string) {
  return fetchMock.mock.calls
    .filter(([called]) => called === path)
    .map(([, init]) => JSON.parse(init?.body as string) as unknown)
}

function type(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

function click(name: string) {
  fireEvent.click(screen.getByRole('button', { name }))
}

describe('sign up with an email address', () => {
  function submitEmail() {
    type('Email', 'new@example.com')
    click('Send verification email')
  }

  it('says that the email was sent', async () => {
    const fetchMock = stubApi({ '/api/signup': () => new Response(null, { status: 204 }) })
    renderAt('/signup')

    submitEmail()

    expect(await screen.findByRole('status')).toHaveTextContent('new@example.com')
    expect(bodiesSentTo(fetchMock, '/api/signup')).toEqual([{ email: 'new@example.com' }])
    click('Use another email address')
    expect(screen.getByLabelText('Email')).toHaveValue('new@example.com')
  })

  it.each([
    ['a used address', 409, { message: 'email already in use' }, 'email already in use'],
    ['an address the server rejects', 400, { error_message: 'operation SignUp: email' }, 'Enter a valid email address.'],
    ['a server failure', 500, { error_message: 'db down' }, 'Request failed with status 500'],
  ])('shows why %s failed', async (_name, status, body, shown) => {
    stubApi({ '/api/signup': () => Response.json(body, { status }) })
    renderAt('/signup')

    submitEmail()

    expect(await screen.findByRole('alert')).toHaveTextContent(shown)
    expect(screen.getByRole('button', { name: 'Send verification email' })).toBeEnabled()
  })

  it('is not shown to a signed-in user', async () => {
    stubApi({})
    setToken('t1')
    const router = renderAt('/signup')

    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
  })
})

describe('opening the verification link', () => {
  const verify = { '/api/signup/verify/tok': () => Response.json({ email: 'new@example.com' }) }

  async function openForm(responses: Record<string, () => Response> = {}) {
    const fetchMock = stubApi({ ...verify, ...responses })
    const router = renderAt('/signup/verify/tok')
    await screen.findByLabelText('Name')
    return { fetchMock, router }
  }

  function fill(name = 'new-user', password = 'password1234', confirmation = password) {
    type('Name', name)
    type('Password', password)
    type('Confirm password', confirmation)
    click('Create account')
  }

  it('creates the account, signs in and goes to the bookmarks', async () => {
    const { fetchMock, router } = await openForm({
      '/api/signup/complete': () => Response.json({ token: 't1' }),
    })
    expect(screen.getByLabelText('Email')).toHaveValue('new@example.com')

    fill()

    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(getToken()).toBe('t1')
    expect(bodiesSentTo(fetchMock, '/api/signup/complete')).toEqual([
      { token: 'tok', name: 'new-user', password: 'password1234' },
    ])
  })

  it.each([
    ['12 characters', 'a'.repeat(12)],
    ['12 Japanese characters', 'あ'.repeat(12)],
    ['72 bytes', 'a'.repeat(72)],
  ])('sends a password of %s', async (_name, password) => {
    const { fetchMock } = await openForm({
      '/api/signup/complete': () => Response.json({ token: 't1' }),
    })

    fill('new-user', password)

    await waitFor(() => expect(bodiesSentTo(fetchMock, '/api/signup/complete')).toHaveLength(1))
  })

  it.each([
    ['ab', 'Use 3 to 30 characters.'],
    ['a'.repeat(31), 'Use 3 to 30 characters.'],
    ['New', 'Use only lowercase letters'],
    ['-new', 'Start and end with'],
    ['new_', 'Start and end with'],
  ])('refuses the name %s', async (name, problem) => {
    const { fetchMock } = await openForm()

    fill(name)

    expect(screen.getByLabelText('Name')).toHaveAccessibleDescription(expect.stringContaining(problem))
    expect(bodiesSentTo(fetchMock, '/api/signup/complete')).toEqual([])
  })

  it.each([
    ['no password', '', '', 'Enter a password.'],
    ['a password of 11 characters', 'a'.repeat(11), 'a'.repeat(11), 'Use at least 12 characters.'],
    // 22 UTF-16 units: characters are counted as code points.
    ['a password of 11 emoji', '🔑'.repeat(11), '🔑'.repeat(11), 'Use at least 12 characters.'],
    ['a password over 72 bytes', 'あ'.repeat(25), 'あ'.repeat(25), 'Use at most 72 bytes'],
    ['two different passwords', 'password1234', 'password1245', 'The passwords do not match.'],
  ])('refuses %s', async (_name, password, confirmation, problem) => {
    const { fetchMock } = await openForm()

    fill('new-user', password, confirmation)

    const label = password === confirmation ? 'Password' : 'Confirm password'
    expect(screen.getByLabelText(label)).toHaveAccessibleDescription(expect.stringContaining(problem))
    expect(bodiesSentTo(fetchMock, '/api/signup/complete')).toEqual([])
  })

  it.each([
    [400, 'invalid name: must not be a reserved name'],
    [409, 'name already in use'],
  ])('shows the %s answer of the backend', async (status, message) => {
    await openForm({ '/api/signup/complete': () => Response.json({ message }, { status }) })

    fill()

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(screen.getByRole('button', { name: 'Create account' })).toBeEnabled()
    expect(screen.getByRole('link', { name: 'Start over' })).toHaveAttribute('href', '/signup')
    expect(getToken()).toBeNull()
  })

  it('sends the user back to the first step when the link is not valid', async () => {
    stubApi({
      '/api/signup/verify/old': () => Response.json({ message: 'invalid or expired token' }, { status: 400 }),
    })
    renderAt('/signup/verify/old')

    expect(await screen.findByRole('alert')).toHaveTextContent('not valid or has expired')
    expect(screen.getByRole('link', { name: 'Start over' })).toHaveAttribute('href', '/signup')
    expect(screen.queryByLabelText('Name')).not.toBeInTheDocument()
  })

  it('offers to retry when the server fails', async () => {
    let failing = true
    stubApi({
      '/api/signup/verify/tok': () =>
        failing ? new Response(null, { status: 500 }) : Response.json({ email: 'new@example.com' }),
    })
    renderAt('/signup/verify/tok')
    const retry = await screen.findByRole('button', { name: 'Retry' })

    failing = false
    fireEvent.click(retry)

    expect(await screen.findByLabelText('Name')).toBeInTheDocument()
  })
})
