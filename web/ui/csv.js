// Impor CSV penerima di form broadcast: file CSV diubah menjadi baris teks
// "nama, nomor/id grup, email, var=nilai, mention=…" yang sama dengan isi kotak penerima,
// supaya hasilnya langsung terlihat (dan bisa diedit) di kotak itu.

// Nama kolom header yang dikenali (sama seperti impor kontak di server, ditambah grup & mention).
const COLS = {
  name: 'name',
  nama: 'name',
  phone: 'phone',
  nomor: 'phone',
  wa: 'phone',
  whatsapp: 'phone',
  hp: 'phone',
  telepon: 'phone',
  no_hp: 'phone',
  no_wa: 'phone',
  group: 'phone',
  grup: 'phone',
  id_grup: 'phone',
  group_id: 'phone',
  email: 'email',
  'e-mail': 'email',
  surel: 'email',
  mention: 'mention',
  mentions: 'mention',
  tags: 'skip',
  tag: 'skip',
  label: 'skip',
}
const VAR_RE = /^[A-Za-z0-9_]{1,40}$/
export const CSV_MAX_ROWS = 50000

// parseCSV: RFC 4180 (kutip ganda, "" di dalam kutip, baris baru di dalam kutip). Pemisah dideteksi
// dari baris pertama: koma, titik koma (Excel berbahasa Indonesia), atau tab.
export function parseCSV(text) {
  text = text.replace(/^﻿/, '')
  const delim = detectDelim(text)
  const rows = []
  let row = [],
    field = '',
    q = false
  for (let i = 0; i < text.length; i++) {
    const c = text[i]
    if (q) {
      if (c === '"') {
        if (text[i + 1] === '"') {
          field += '"'
          i++
        } else q = false
      } else field += c
    } else if (c === '"' && field === '') q = true
    else if (c === delim) {
      row.push(field)
      field = ''
    } else if (c === '\n' || c === '\r') {
      if (c === '\r' && text[i + 1] === '\n') i++
      row.push(field)
      rows.push(row)
      row = []
      field = ''
    } else field += c
  }
  if (field !== '' || row.length) {
    row.push(field)
    rows.push(row)
  }
  return rows.filter((r) => r.some((v) => v.trim() !== ''))
}

function detectDelim(text) {
  let first = '',
    q = false
  for (const c of text) {
    if (c === '"') q = !q
    else if (!q && (c === '\n' || c === '\r')) break
    if (!q) first += c
  }
  const n = (d) => first.split(d).length - 1
  return [';', '\t'].reduce((best, d) => (n(d) > n(best) ? d : best), ',')
}

const looksLikeData = (v) => /@/.test(v) || /^\+?[\d\s().-]{8,}$/.test(v.trim())

// csvToLines mengubah teks CSV menjadi baris kotak penerima.
// Hasil: { lines: string[], notes: string[] } atau { error }.
export function csvToLines(text) {
  const rows = parseCSV(text)
  if (!rows.length) return { error: 'File CSV kosong.' }

  const head = rows[0].map((h) => h.trim().replace(/\s+/g, '_'))
  let cols = head.map((h) => COLS[h.toLowerCase()] ?? (VAR_RE.test(h) ? 'var:' + h : 'bad'))
  let data = rows.slice(1)
  const notes = []
  if (!cols.includes('phone') && !cols.includes('email')) {
    if (!rows[0].some(looksLikeData)) {
      return { error: 'Header CSV wajib punya kolom nomor atau email (mis. nama, nomor, email, …).' }
    }
    // tanpa header: urutan kolom dianggap nama, nomor, email, lalu sisanya diabaikan
    cols = rows[0].map((_, i) => ['name', 'phone', 'email'][i] ?? 'skip')
    data = rows
    notes.push('Tanpa header: kolom dibaca sebagai nama, nomor, email.')
  }
  const dupAt = cols.findIndex((c, i) => c !== 'skip' && c !== 'bad' && cols.indexOf(c) !== i)
  if (dupAt >= 0 && data !== rows) {
    return {
      error: `Kolom "${rows[0][cols.indexOf(cols[dupAt])].trim()}" dan "${rows[0][dupAt].trim()}" sama-sama dibaca sebagai kolom ${{ name: 'nama', phone: 'nomor' }[cols[dupAt]] ?? cols[dupAt].replace(/^var:/, '')}.`,
    }
  }
  const ignored = rows[0]
    .filter((_, i) => cols[i] === 'skip' || cols[i] === 'bad')
    .map((h) => h.trim())
    .filter(Boolean)
  if (ignored.length && data !== rows) notes.push(`Kolom diabaikan: ${ignored.join(', ')}.`)
  if (data.length > CSV_MAX_ROWS) return { error: `CSV berisi ${data.length} baris; maksimal ${CSV_MAX_ROWS}.` }

  // nilai berisi koma/baris baru akan memecah format kotak penerima: diganti spasi
  let cleaned = 0
  const clean = (v) => {
    const out = v
      .replace(/[\r\n,]+/g, ' ')
      .replace(/\s{2,}/g, ' ')
      .trim()
    if (out !== v.trim()) cleaned++
    return out
  }
  const lines = []
  let empty = 0
  for (const r of data) {
    const f = { name: '', phone: '', email: '', mention: '' }
    const vars = []
    cols.forEach((c, i) => {
      const v = clean(r[i] ?? '')
      if (!v || c === 'skip' || c === 'bad') return
      if (c.startsWith('var:')) vars.push(`${c.slice(4)}=${v}`)
      else
        f[c] =
          c === 'mention'
            ? v
                .split(/[;\s]+/)
                .filter(Boolean)
                .join(';')
            : v
    })
    if (!f.phone && !f.email) {
      empty++
      continue
    }
    const extra = [...vars, ...(f.mention ? [`mention=${f.mention}`] : [])]
    lines.push([f.name, f.phone, f.email, ...extra].join(', ').replace(/(, )+$/, ''))
  }
  if (empty) notes.push(`${empty} baris tanpa nomor & email dilewati.`)
  if (cleaned) notes.push(`${cleaned} nilai berisi koma/baris baru diganti spasi.`)
  if (!lines.length) return { error: 'Tidak ada baris dengan nomor atau email.' }
  return { lines, notes }
}
