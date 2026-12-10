/// <reference types="vitest/config" />
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// The app calls the API under /api so that API paths such as /bookmarks and
// /signup do not collide with page URLs. The backend itself serves them without
// the prefix, so the dev server strips it. Whatever serves the app in
// production has to do the same.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    // The Google redirect URL names this port, so do not silently move.
    strictPort: true,
    proxy: {
      '^/api/': {
        target: 'http://127.0.0.1:8080',
        rewrite: (path) => path.replace(/^\/api/, ''),
      },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test-setup.ts'],
  },
})
