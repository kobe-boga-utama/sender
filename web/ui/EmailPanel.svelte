<script>
  import { onMount } from 'svelte'
  import { api } from './api.js'
  import Icon from './Icon.svelte'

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

  const OK = 'bg-emerald-500/10 text-emerald-700 ring-emerald-500/25 dark:text-emerald-300'
  const BAD = 'bg-red-500/10 text-red-700 ring-red-500/20 dark:text-red-300'
</script>

<!-- satu card di grid Layanan, sejajar card sesi WA -->
<article class="card flex flex-col p-4">
  <div class="flex items-start gap-2.5">
    <span class="grid size-9 shrink-0 place-items-center rounded-lg bg-blue-500/10 text-blue-600 dark:text-blue-400"><Icon name="mail" size={17} /></span>
    <div class="min-w-0 flex-1">
      <h3 class="truncate font-semibold">Email · SMTP</h3>
      <p class="truncate text-xs text-ink-3">{info ? `${info.host}:${info.port}${info.auth ? ' · dengan auth' : ''}` : 'Status server'}</p>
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
      <p class="mt-2 line-clamp-2 text-xs text-red-600 dark:text-red-400" title={info.error}>SMTP tidak merespons: <span class="font-mono">{info.error}</span></p>
    {/if}
    <div class="mt-3 grid grid-cols-3 gap-2">
      <div class="col-span-3 min-w-0 rounded-lg bg-surface-2/70 px-2.5 py-2">
        <span class="block text-[11px] text-ink-3">Pengirim</span>
        <span class="block truncate text-sm font-medium" title={info.from}>{info.from}</span>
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
    <button type="button" onclick={() => (open = !open)} aria-expanded={open}
      class="btn py-1 text-xs {open ? 'btn-primary' : 'btn-secondary'}"><Icon name="send" size={12} />Tes kirim</button>
    {#if info?.inbox_url}
      <a href={info.inbox_url} target="_blank" rel="noopener" class="btn btn-secondary py-1 text-xs">Buka inbox <Icon name="external" size={12} /></a>
    {/if}
  </div>

  {#if open}
    <form onsubmit={sendTest} class="mt-3 grid gap-2.5 rounded-lg bg-surface-2/70 p-3">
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
        <input id="et-text" class="input" bind:value={text} required />
      </div>
      <button disabled={busy || !info?.reachable} class="btn btn-primary"><Icon name="send" size={14} />{busy ? 'Mengirim…' : 'Kirim email tes'}</button>
      <p class="hint">Langsung lewat SMTP, tanpa antrean. Maks 1 tes per 10 detik.</p>
      {#if result}
        <p class="text-sm {result.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-red-600 dark:text-red-400'}">{result.ok ? '✓' : '✕'} {result.msg}</p>
      {/if}
    </form>
  {/if}
</article>
