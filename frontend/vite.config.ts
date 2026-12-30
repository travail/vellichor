import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { configDefaults, defineConfig } from 'vitest/config'

// The app calls the API under /api so that API paths such as /bookmarks and
// /signup do not collide with page URLs. The backend itself mounts the API
// under /api/, so the dev server forwards /api/ requests as-is.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    // The Google redirect URL names this port, so do not silently move.
    strictPort: true,
    proxy: {
      '^/api/': {
        target: 'http://127.0.0.1:8080',
      },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test-setup.ts'],
    exclude: [...configDefaults.exclude, 'e2e/**'],
  },
})
