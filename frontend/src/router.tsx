/* eslint-disable react-refresh/only-export-components */
import { lazy } from 'react'
import { createBrowserRouter, type RouteObject } from 'react-router'
import { RequireSession } from './auth/RequireSession'
import { BookmarkListPage } from './routes/BookmarkListPage'
import { ErrorPage } from './routes/ErrorPage'
import { NotFoundPage } from './routes/NotFoundPage'
import { RootLayout, type RouteHandle } from './routes/RootLayout'

const AccountSettingsPage = lazy(() =>
  import('./routes/AccountSettingsPage').then((m) => ({ default: m.AccountSettingsPage })),
)
const BookmarkPage = lazy(() => import('./routes/BookmarkPage').then((m) => ({ default: m.BookmarkPage })))
const ConfirmEmailChangePage = lazy(() =>
  import('./routes/ConfirmEmailChangePage').then((m) => ({ default: m.ConfirmEmailChangePage })),
)
const GoogleCallbackPage = lazy(() =>
  import('./routes/GoogleCallbackPage').then((m) => ({ default: m.GoogleCallbackPage })),
)
const NewBookmarkPage = lazy(() => import('./routes/NewBookmarkPage').then((m) => ({ default: m.NewBookmarkPage })))
const PasswordResetConfirmPage = lazy(() =>
  import('./routes/PasswordResetConfirmPage').then((m) => ({ default: m.PasswordResetConfirmPage })),
)
const PasswordResetRequestPage = lazy(() =>
  import('./routes/PasswordResetRequestPage').then((m) => ({ default: m.PasswordResetRequestPage })),
)
const SignInPage = lazy(() => import('./routes/SignInPage').then((m) => ({ default: m.SignInPage })))
const SignUpPage = lazy(() => import('./routes/SignUpPage').then((m) => ({ default: m.SignUpPage })))
const TagManagementPage = lazy(() =>
  import('./routes/TagManagementPage').then((m) => ({ default: m.TagManagementPage })),
)
const UserBookmarksPage = lazy(() =>
  import('./routes/UserBookmarksPage').then((m) => ({ default: m.UserBookmarksPage })),
)
const VerifyEmailPage = lazy(() => import('./routes/VerifyEmailPage').then((m) => ({ default: m.VerifyEmailPage })))

const title = (value: string): RouteHandle => ({ title: value })

export const routes: RouteObject[] = [
  {
    path: '/',
    element: <RootLayout />,
    errorElement: <ErrorPage />,
    children: [
      {
        errorElement: <ErrorPage />,
        children: [
          {
            element: <RequireSession />,
            children: [
              { index: true, element: <BookmarkListPage />, handle: title('Bookmarks') },
              { path: 'bookmarks/new', element: <NewBookmarkPage />, handle: title('New bookmark') },
              { path: 'bookmarks/:id', element: <BookmarkPage />, handle: title('Edit bookmark') },
              { path: 'tags', element: <TagManagementPage />, handle: title('Tags') },
              { path: 'settings', element: <AccountSettingsPage />, handle: title('Account settings') },
              {
                path: 'settings/email/confirm',
                element: <ConfirmEmailChangePage />,
                handle: title('Confirm email change'),
              },
            ],
          },
          { path: 'signin', element: <SignInPage />, handle: title('Sign in') },
          { path: 'signup', element: <SignUpPage />, handle: title('Sign up') },
          { path: 'signup/verify/:token', element: <VerifyEmailPage />, handle: title('Verify email') },
          { path: 'password-reset', element: <PasswordResetRequestPage />, handle: title('Reset password') },
          {
            path: 'password-reset/confirm',
            element: <PasswordResetConfirmPage />,
            handle: title('Set a new password'),
          },
          // GOOGLE_REDIRECT_URL points here.
          { path: 'auth/google/callback', element: <GoogleCallbackPage />, handle: title('Google sign-in') },
          // /@{username}
          { path: ':handle', element: <UserBookmarksPage /> },
          { path: '*', element: <NotFoundPage />, handle: title('Page not found') },
        ],
      },
    ],
  },
]

export const router = createBrowserRouter(routes)
