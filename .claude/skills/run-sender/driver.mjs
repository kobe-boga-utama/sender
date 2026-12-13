// Screenshot driver untuk UI Sender: login lalu potret halaman.
// Pakai: PW_DIR=<dir berisi node_modules/playwright-core> node driver.mjs <url> <user> <pass> <tab> <out.png>
import { createRequire } from 'node:module'
const require = createRequire(process.env.PW_DIR + '/')
const { chromium } = require('playwright-core')

const [url, user, pass, tab = 'Layanan', out = 'shot.png'] = process.argv.slice(2)
const b = await chromium.launch()
const p = await b.newPage({ viewport: { width: 1100, height: 1000 } })
await p.goto(url.replace(/\/$/, '') + '/#/login') // "/" sekarang halaman depan publik
await p.fill('input:not([type=password])', user)
await p.fill('input[type=password]', pass)
await p.keyboard.press('Enter')
await p.getByRole('link', { name: tab }).or(p.getByRole('button', { name: tab })).first().click()
await p.waitForTimeout(1500) // panel memuat data via polling
await p.screenshot({ path: out, fullPage: true })
await b.close()
console.log('ok', out)
