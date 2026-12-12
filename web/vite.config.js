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

// host dari PUBLIC_URL; nilai yang bukan URL lengkap (mis. tanpa https://) diabaikan dengan peringatan
function publicHost() {
  const u = process.env.PUBLIC_URL
  if (!u) return []
  if (!URL.canParse(u)) {
    console.warn(`[vite] PUBLIC_URL "${u}" bukan URL lengkap (contoh: https://sender-dev.domainanda.com), diabaikan`)
    return []
  }
  return [new URL(u).hostname]
}

export default defineConfig({
  plugins: [tailwindcss(), svelte(), scalar()],
  build: { outDir: 'dist', emptyOutDir: true },
  // make dev-ui: semua rute milik server Go diteruskan ke :8080 (ubah lewat SENDER_API bila port lain)
  server: {
    // dev lewat Cloudflare Tunnel: host dari PUBLIC_URL (DEV_PUBLIC_URL di docker-compose.dev.yml)
    // dan Quick Tunnel (*.trycloudflare.com, URL acak)
    allowedHosts: ['.trycloudflare.com', ...publicHost()],
    // /webhooks tidak diteruskan (sama seperti nginx produksi): WAHA memanggil producer langsung,
    // dan lewat tunnel rute itu tidak boleh terbuka ke internet.
    proxy: Object.fromEntries(
      ['/api', '/openapi.json', '/docs', '/files', '/unsubscribe', '/healthz'].map((p) => [
        p,
        {
          target: process.env.SENDER_API ?? 'http://localhost:8080',
          // IP klien ke X-Forwarded-For (producer memercayainya lewat TRUSTED_PROXIES);
          // X-Real-IP kiriman klien dibuang karena producer mendahulukannya.
          xfwd: true,
          configure: (proxy) => proxy.on('proxyReq', (req) => req.removeHeader('x-real-ip')),
        },
      ]),
    ),
  },
})
