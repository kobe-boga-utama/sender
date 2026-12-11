<script>
  import { onMount } from 'svelte'
  import { api } from './api.js'
  import Icon from './Icon.svelte'
  import Modal from './Modal.svelte'

  let info = $state(null)
  let error = $state('')

  async function load() {
    try {
      info = await api('/api/ui/email')
      error = ''
    } catch (e) {
      error = e.message
    }
  }

  onMount(() => {
    load()
    const t = setInterval(load, 10000)
    return () => clearInterval(t)
  })

  // ---- tes kirim: langsung lewat SMTP, tanpa antrean
  let open = $state(false)
  let to = $state('')
  let subject = $state('Tes email dari Sender')
  let text = $state('Ini email tes dari Sender. Abaikan jika tidak merasa meminta.')
  let busy = $state(false)
  let result = $state(null)

  async function sendTest(e) {
    e.preventDefault()
    busy = true
    try {
      const r = await api('/api/ui/email/test', { method: 'POST', body: { to, subject, text } })
      result = { ok: true, msg: `Terkirim ke ${r.to} · ${new Date().toLocaleTimeString('id-ID')}` }
      load()
    } catch (err) {
      result = { ok: false, msg: err.message }
    } finally {
      busy = false
    }
  }

  const fromAddr = (f) => (f?.match(/<([^>]+)>/)?.[1] ?? f ?? '').trim().toLowerCase()
  const ENC = { ssl: 'SSL/TLS', starttls: 'STARTTLS', auto: 'STARTTLS bila ada', none: 'tanpa enkripsi' }
  const OK = 'bg-emerald-500/10 text-emerald-700 ring-emerald-500/25 dark:text-emerald-300'
  const BAD = 'bg-red-500/10 text-red-700 ring-red-500/20 dark:text-red-300'
</script>

<!-- satu card di grid Layanan, sejajar card sesi WA -->
<article class="card flex flex-col p-4">
  <div class="flex items-start gap-2.5">
    <span class="grid size-9 shrink-0 place-items-center rounded-lg bg-blue-500/10 text-blue-600 dark:text-blue-400"><Icon name="mail" size={17} /></span>
    <div class="min-w-0 flex-1">
      <h3 class="truncate font-semibold">Email · SMTP</h3>
      <p class="truncate text-xs text-ink-3" title={info?.user ? `Login sebagai ${info.user}` : ''}>{info ? `${info.host}:${info.port} · ${ENC[info.encryption] ?? info.encryption ?? '?'}${info.auth ? ' · login' : ''}` : 'Status server'}</p>
    </div>
    {#if info}
      <span class="inline-flex shrink-0 items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset {info.reachable ? OK : BAD}">
        <span class="size-1.5 rounded-full {info.reachable ? 'bg-emerald-500' : 'bg-red-500'}"></span>{info.reachable ? 'Terhubung' : 'Tidak terjangkau'}
      </span>
    {/if}
  </div>

  {#if error}
    <p class="mt-3 text-sm text-red-600 dark:text-red-400">{error}</p>
  {:else if info}
    {#if !info.reachable}
      <p class="mt-2 line-clamp-3 text-xs text-red-600 dark:text-red-400" title={info.error}>SMTP gagal: <span class="font-mono">{info.error}</span></p>
    {/if}
    <div class="mt-3 grid grid-cols-3 gap-2">
      <div class="col-span-3 min-w-0 rounded-lg bg-surface-2/70 px-2.5 py-2">
        <span class="block text-[11px] text-ink-3">Pengirim</span>
        <span class="block truncate text-sm font-medium" title={info.from}>{info.from}</span>
        {#if info.user && fromAddr(info.from) && fromAddr(info.from) !== info.user.toLowerCase()}
          <span class="mt-0.5 block text-[11px] text-amber-700 dark:text-amber-300" title="Gmail/Outlook mengganti From yang bukan milik akun, atau menolaknya">Berbeda dengan akun login {info.user}: bisa ditulis ulang provider</span>
        {/if}
      </div>
      <div class="rounded-lg bg-surface-2/70 px-2.5 py-2">
        <span class="block text-[11px] text-ink-3">Hari ini</span>
        <span class="block text-base font-semibold tabular-nums">{info.sent_today ?? 0}</span>
      </div>
      <div class="rounded-lg bg-surface-2/70 px-2.5 py-2">
        <span class="block text-[11px] text-ink-3">Antre</span>
        <span class="block text-base font-semibold tabular-nums">{info.queue?.queued ?? 0}</span>
      </div>
      <div class="rounded-lg bg-surface-2/70 px-2.5 py-2">
        <span class="block text-[11px] text-ink-3">Tertua</span>
        <span class="block text-base font-semibold tabular-nums {info.queue?.oldest_age_seconds > 900 ? 'text-red-600 dark:text-red-400' : ''}">
          {info.queue?.oldest_age_seconds ? `${Math.round(info.queue.oldest_age_seconds / 60)} mnt` : '—'}
        </span>
      </div>
    </div>
  {:else}
    <p class="mt-3 text-sm text-ink-3">Memuat…</p>
  {/if}

  <div class="mt-auto flex flex-wrap gap-2 pt-3">
    <button type="button" onclick={() => ((result = null), (open = true))} aria-haspopup="dialog"
      class="btn btn-secondary py-1 text-xs"><Icon name="send" size={12} />Tes kirim</button>
    {#if info?.inbox_url}
      <a href={info.inbox_url} target="_blank" rel="noopener" class="btn btn-secondary py-1 text-xs">Buka inbox <Icon name="external" size={12} /></a>
    {/if}
  </div>
</article>

<Modal {open} onclose={() => (open = false)} title="Tes kirim email"
  subtitle={info ? `${info.host}:${info.port} · dari ${info.from}` : ''}>
    <form onsubmit={sendTest} class="grid gap-3">
      <div>
        <label class="label text-xs" for="et-to">Alamat tujuan</label>
        <input id="et-to" type="email" class="input" bind:value={to} placeholder="nama@contoh.id" required />
      </div>
      <div>
        <label class="label text-xs" for="et-subj">Subject</label>
        <input id="et-subj" class="input" bind:value={subject} />
      </div>
      <div>
        <label class="label text-xs" for="et-text">Pesan</label>
        <textarea id="et-text" class="input" rows="3" bind:value={text} required></textarea>
      </div>
      <button disabled={busy || !info?.reachable} class="btn btn-primary"><Icon name="send" size={14} />{busy ? 'Mengirim…' : 'Kirim email tes'}</button>
      {#if info && !info.reachable}
        <p class="text-xs text-amber-700 dark:text-amber-300">Server SMTP tidak terjangkau — tes bisa dikirim setelah koneksi pulih.</p>
      {:else}
        <p class="hint">Langsung lewat SMTP, tanpa antrean. Maks 1 tes per 10 detik.</p>
      {/if}
      {#if result}
        <p class="text-sm {result.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-red-600 dark:text-red-400'}">{result.ok ? '✓' : '✕'} {result.msg}</p>
      {/if}
    </form>
</Modal>
