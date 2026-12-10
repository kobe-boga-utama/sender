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
  server: { proxy: { '/api': 'http://localhost:8080', '/openapi.json': 'http://localhost:8080' } },
})
