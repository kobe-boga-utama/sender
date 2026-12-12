import { copyFileSync, mkdirSync } from 'node:fs'
import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import tailwindcss from '@tailwindcss/vite'

// Salin bundle Scalar (halaman /docs) ke dist agar ikut ter-embed tanpa CDN.
const scalar = () => ({
  name: 'copy-scalar',
  closeBundle() {
    mkdirSync('dist/docs', { recursive: true })
    copyFileSync('node_modules/@scalar/api-reference/dist/browser/standalone.js', 'dist/docs/scalar.js')
  },
})

export default defineConfig({
  plugins: [tailwindcss(), svelte(), scalar()],
  build: { outDir: 'dist', emptyOutDir: true },
  // make dev-ui: semua rute milik server Go diteruskan ke :8080 (ubah lewat SENDER_API bila port lain)
  server: {
    proxy: Object.fromEntries(
      ['/api', '/openapi.json', '/docs', '/files', '/webhooks', '/unsubscribe', '/healthz']
        .map((p) => [p, process.env.SENDER_API ?? 'http://localhost:8080']),
    ),
  },
})
