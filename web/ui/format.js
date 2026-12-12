// Helper tampilan bersama (pratinjau WA / email, waktu relatif).

export const esc = (s = '') =>
  s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c])

// Format WhatsApp → HTML aman (di-escape dulu): ```mono```, *tebal*, _miring_, ~coret~
export const waHtml = (s = '') =>
  esc(s)
    .replace(/```([\s\S]+?)```/g, '<code class="font-mono text-[13px]">$1</code>')
    .replace(/(^|[\s(])\*(\S(?:[^*\n]*\S)?)\*(?=$|[\s.,!?:;)])/gm, '$1<b>$2</b>')
    .replace(/(^|[\s(])_(\S(?:[^_\n]*\S)?)_(?=$|[\s.,!?:;)])/gm, '$1<i>$2</i>')
    .replace(/(^|[\s(])~(\S(?:[^~\n]*\S)?)~(?=$|[\s.,!?:;)])/gm, '$1<s>$2</s>')

// Ringkasan teks dari HTML (untuk kartu daftar; bukan untuk pengiriman)
export const stripHtml = (s = '') =>
  s
    .replace(/<(br|\/p|\/div|\/li|\/h\d)[^>]*>/gi, '\n')
    .replace(/<[^>]*>/g, '')
    .replace(/&nbsp;/g, ' ')
    .replace(/&amp;/g, '&')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/\n{2,}/g, '\n')
    .trim()

export const emailDoc = (body) =>
  `<!doctype html><meta charset="utf-8"><style>body{font:14px/1.6 system-ui,-apple-system,"Segoe UI",sans-serif;margin:0;padding:16px 18px;color:#1f2937;background:#fff}img{max-width:100%}a{color:#4f46e5}h1,h2,h3{line-height:1.3}</style>${body}`

export const VAR_RE = /\{\{\s*(\w+)\s*\}\}/g
export const varsOf = (...texts) => [...new Set(texts.flatMap((t) => [...(t ?? '').matchAll(VAR_RE)].map((m) => m[1])))]

const rtf = new Intl.RelativeTimeFormat('id', { numeric: 'auto' })
export function relTime(s) {
  if (!s) return '–'
  const sec = (new Date(s) - Date.now()) / 1000
  for (const [u, n] of [
    ['year', 31536000],
    ['month', 2592000],
    ['day', 86400],
    ['hour', 3600],
    ['minute', 60],
  ]) {
    if (Math.abs(sec) >= n) return rtf.format(Math.round(sec / n), u)
  }
  return 'baru saja'
}

const dec = (x) => x.toFixed(1).replace(/\.0$/, '')
export const fmtSize = (n) =>
  n >= 1 << 30
    ? `${dec(n / (1 << 30))} GB`
    : n >= 1 << 20
      ? `${dec(n / (1 << 20))} MB`
      : n >= 1 << 10
        ? `${Math.round(n / (1 << 10))} KB`
        : `${n} B`

export const fileExt = (name) => (/\.([a-z0-9]{1,5})$/i.exec(name)?.[1] ?? 'file').toUpperCase()
export const isImage = (mime) =>
  mime === 'image/jpeg' || mime === 'image/png' || mime === 'image/gif' || mime === 'image/webp'
