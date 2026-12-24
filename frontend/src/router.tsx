import { createBrowserRouter, type RouteObject } from 'react-router'
import { RequireSession } from './auth/RequireSession'
import { BookmarkListPage } from './routes/BookmarkListPage'
import { BookmarkPage } from './routes/BookmarkPage'
import { ErrorPage } from './routes/ErrorPage'
import { GoogleCallbackPage } from './routes/GoogleCallbackPage'
import { NewBookmarkPage } from './routes/NewBookmarkPage'
import { NotFoundPage } from './routes/NotFoundPage'
import { RootLayout } from './routes/RootLayout'
import { SignInPage } from './routes/SignInPage'
import { SignUpPage } from './routes/SignUpPage'
import { UserBookmarksPage } from './routes/UserBookmarksPage'
import { VerifyEmailPage } from './routes/VerifyEmailPage'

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
              { index: true, element: <BookmarkListPage /> },
              { path: 'bookmarks/new', element: <NewBookmarkPage /> },
              { path: 'bookmarks/:id', element: <BookmarkPage /> },
            ],
          },
          { path: 'signin', element: <SignInPage /> },
          { path: 'signup', element: <SignUpPage /> },
          { path: 'signup/verify/:token', element: <VerifyEmailPage /> },
          // GOOGLE_REDIRECT_URL points here.
          { path: 'auth/google/callback', element: <GoogleCallbackPage /> },
          // /@{username}
          { path: ':handle', element: <UserBookmarksPage /> },
          { path: '*', element: <NotFoundPage /> },
        ],
      },
    ],
  },
]

export const router = createBrowserRouter(routes)
