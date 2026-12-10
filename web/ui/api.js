export class ApiError extends Error {
  constructor(status, body) {
    super(body?.error || `HTTP ${status}`)
    this.status = status
    this.details = body?.details
  }
}

export async function api(path, { method = 'GET', body } = {}) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : {},
    body: body ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(res.status, data)
  return data
}

export const fmtTime = (s) =>
  s ? new Date(s).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' }) : '—'

const tone = {
  slate: 'bg-slate-500/10 text-slate-600 ring-slate-500/20 dark:text-slate-300',
  sky: 'bg-sky-500/10 text-sky-700 ring-sky-500/20 dark:text-sky-300',
  blue: 'bg-blue-500/10 text-blue-700 ring-blue-500/20 dark:text-blue-300',
  emerald: 'bg-emerald-500/10 text-emerald-700 ring-emerald-500/25 dark:text-emerald-300',
  red: 'bg-red-500/10 text-red-700 ring-red-500/20 dark:text-red-300',
  amber: 'bg-amber-500/10 text-amber-700 ring-amber-500/25 dark:text-amber-300',
  violet: 'bg-violet-500/10 text-violet-700 ring-violet-500/20 dark:text-violet-300',
}

export const STATUS_STYLE = {
  queued: tone.slate,
  sending: tone.sky,
  sent: tone.blue,
  delivered: tone.emerald,
  read: tone.emerald,
  failed: tone.red,
  skipped: tone.amber,
  cancelled: tone.slate,
  scheduled: tone.violet,
  processing: tone.sky,
  completed: tone.emerald,
  partial: tone.amber,
}

// warna segmen progress bar
export const STATUS_BAR = {
  queued: 'bg-slate-400/50',
  sending: 'bg-sky-400',
  sent: 'bg-blue-500',
  delivered: 'bg-emerald-400',
  read: 'bg-emerald-600',
  failed: 'bg-red-500',
  skipped: 'bg-amber-400',
  cancelled: 'bg-slate-400/30',
}
export const BAR_ORDER = ['read', 'delivered', 'sent', 'sending', 'queued', 'failed', 'skipped', 'cancelled']

// uploadFile: unggahan bertahap yang tahan koneksi jelek (POST/PATCH /api/v1/uploads).
// File dikirim per potongan; tiap potongan diberi checksum sha256 (bila browser mendukung) sehingga
// isi yang rusak ditolak server. Bila koneksi putus/macet, klien menunggu (backoff, atau langsung saat
// browser kembali online), menanyakan offset terakhir ke server, lalu MELANJUTKAN — tidak dari nol.
// onStatus(msg) dipanggil dengan pesan saat mencoba ulang ('' saat normal kembali).
// Mengembalikan { promise, abort }; promise resolve ke metadata file dari server.
const MIN_CHUNK = 256 << 10
const MAX_FAILS = 40 // ±15 menit mencoba ulang (jeda maks 30 dtk)
const STALL_MS = 30_000 // tanpa progres selama ini = koneksi macet

export function uploadFile(file, onProgress, onStatus) {
  let xhr = null
  let cancelled = false
  let wake = null
  let uploadId = ''

  // satu request; status 0 = gagal jaringan/macet/dibatalkan
  function send(method, url, body, headers = {}, onUp) {
    return new Promise((resolve) => {
      xhr = new XMLHttpRequest()
      xhr.open(method, url)
      for (const [k, v] of Object.entries(headers)) xhr.setRequestHeader(k, v)
      let stall
      const arm = () => {
        clearTimeout(stall)
        stall = setTimeout(() => xhr.abort(), STALL_MS)
      }
      xhr.upload.onprogress = (e) => {
        arm()
        onUp?.(e.loaded)
      }
      const done = (status) => {
        clearTimeout(stall)
        let data = null
        try {
          data = JSON.parse(xhr.responseText)
        } catch {}
        resolve({ status, data })
      }
      xhr.onload = () => done(xhr.status)
      xhr.onerror = xhr.onabort = () => done(0)
      arm()
      xhr.send(body ?? null)
    })
  }

  // tunggu ms, atau lebih cepat bila browser kembali online / dibatalkan
  const sleep = (ms) =>
    new Promise((res) => {
      const t = setTimeout(fin, ms)
      function fin() {
        clearTimeout(t)
        window.removeEventListener('online', fin)
        wake = null
        res()
      }
      window.addEventListener('online', fin)
      wake = fin
    })

  async function chunkSum(blob) {
    if (!crypto?.subtle) return '' // bukan secure context (http ke IP): server tetap memverifikasi ukuran & urutan
    const d = new Uint8Array(await crypto.subtle.digest('SHA-256', await blob.arrayBuffer()))
    return btoa(String.fromCharCode(...d))
  }

  const fail = (status, data, msg) => new ApiError(status, data?.error ? data : { error: msg ?? `HTTP ${status}` })
  const aborted = () => new ApiError(0, { error: 'dibatalkan' })
  const retryable = (r) => r.status === 0 || r.status === 408 || r.status === 429 || r.status >= 500 || (r.status === 400 && r.data?.details?.offset != null)

  const promise = (async () => {
    let fails = 0
    // tunggu dengan backoff; lempar bila sudah terlalu sering gagal
    const backoff = async () => {
      if (cancelled) throw aborted()
      if (++fails > MAX_FAILS) throw new ApiError(0, { error: 'Koneksi terlalu tidak stabil, unggahan dihentikan. Coba lagi nanti.' })
      onStatus?.(navigator.onLine === false ? 'Offline — menunggu koneksi…' : `Koneksi terputus — mencoba lagi (${fails})…`)
      await sleep(Math.min(30_000, 1000 * 2 ** Math.min(fails - 1, 5)))
      if (cancelled) throw aborted()
    }

    let r
    for (;;) {
      r = await send('POST', '/api/v1/uploads', JSON.stringify({ name: file.name, size: file.size, mime: file.type }), { 'Content-Type': 'application/json' })
      if (r.status === 201) break
      if (cancelled) throw aborted()
      if (!retryable(r)) throw fail(r.status, r.data, r.status === 413 ? 'File terlalu besar' : undefined)
      await backoff()
    }
    uploadId = r.data.id
    let offset = 0
    let chunk = Math.min(r.data.chunk_size || 8 << 20, 4 << 20)

    for (;;) {
      if (cancelled) throw aborted()
      const blob = file.slice(offset, Math.min(offset + chunk, file.size))
      const headers = { 'Upload-Offset': String(offset), 'Content-Type': 'application/offset+octet-stream' }
      const sum = await chunkSum(blob)
      if (sum) headers['Upload-Checksum'] = 'sha256 ' + sum
      const base = offset
      const t0 = Date.now()
      r = await send('PATCH', `/api/v1/uploads/${uploadId}`, blob, headers, (n) => onProgress?.((base + n) / file.size))
      if (cancelled) throw aborted()

      if (r.status === 201) return r.data.file
      if (r.status === 200) {
        if (fails) onStatus?.('')
        fails = 0
        offset = r.data.offset
        if (Date.now() - t0 < 4000) chunk = Math.min(chunk * 2, r.data.chunk_size || 8 << 20) // koneksi lancar: potongan lebih besar
        continue
      }
      if (r.status === 409 || r.status === 422) {
        // posisi berbeda / potongan rusak di jalan: lanjutkan dari posisi yang dicatat server
        offset = r.data?.details?.offset ?? offset
        if (r.status === 422) await backoff()
        continue
      }
      if (r.status === 404) throw fail(404, r.data, 'Sesi unggahan kedaluwarsa, unggah ulang file ini')
      if (!retryable(r)) throw fail(r.status, r.data)

      // koneksi putus/macet: potongan diperkecil, tunggu, lalu tanya server sudah sampai mana
      chunk = Math.max(MIN_CHUNK, chunk >> 1)
      for (;;) {
        await backoff()
        const g = await send('GET', `/api/v1/uploads/${uploadId}`)
        if (g.status === 200) {
          if (g.data.complete) return g.data.file
          offset = g.data.offset
          onProgress?.(offset / file.size)
          break
        }
        if (g.status === 404) throw fail(404, g.data, 'Sesi unggahan kedaluwarsa, unggah ulang file ini')
        if (!retryable(g)) throw fail(g.status, g.data)
      }
    }
  })()

  const abort = () => {
    cancelled = true
    xhr?.abort()
    wake?.()
    if (uploadId) fetch(`/api/v1/uploads/${uploadId}`, { method: 'DELETE', credentials: 'same-origin' }).catch(() => {})
  }
  return { promise, abort }
}
