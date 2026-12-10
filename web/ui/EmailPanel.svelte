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

<section class="card mb-4 overflow-hidden">
  <div class="flex flex-wrap items-center justify-between gap-2 px-4 py-2">
    <div class="flex items-center gap-2.5">
      <span class="grid size-7 place-items-center rounded-lg bg-blue-500/10 text-blue-600 dark:text-blue-400"><Icon name="mail" size={16} /></span>
      <div>
        <h2 class="text-sm leading-tight font-semibold">Email · SMTP</h2>
        <p class="text-xs text-ink-3">{info ? `${info.host}:${info.port}${info.auth ? ' · dengan auth' : ''}` : 'Status server'}</p>
      </div>
      {#if info}
        <span class="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset {info.reachable ? OK : BAD}">
          <span class="size-1.5 rounded-full {info.reachable ? 'bg-emerald-500' : 'bg-red-500'}"></span>{info.reachable ? 'Terhubung' : 'Tidak terjangkau'}
        </span>
      {/if}
    </div>
    <div class="flex gap-2">
      <button type="button" onclick={() => (open = !open)} aria-expanded={open}
        class="btn py-1.5 text-xs {open ? 'btn-primary' : 'btn-secondary'}"><Icon name="send" size={12} />Tes kirim</button>
      {#if info?.inbox_url}
        <a href={info.inbox_url} target="_blank" rel="noopener" class="btn btn-secondary py-1.5 text-xs">Buka inbox <Icon name="external" size={12} /></a>
      {/if}
    </div>
  </div>

  {#if error}
    <p class="border-t border-line px-4 py-2 text-sm text-red-600 dark:text-red-400">{error}</p>
  {:else if info}
    {#if !info.reachable}
      <p class="border-t border-line px-4 py-2 text-sm text-red-600 dark:text-red-400">Server SMTP tidak merespons: <span class="font-mono text-xs">{info.error}</span></p>
    {/if}
    <dl class="grid grid-cols-2 divide-line border-t border-line sm:grid-cols-4 sm:divide-x">
      <div class="px-4 py-2"><dt class="text-xs text-ink-3">Pengirim</dt><dd class="truncate text-sm font-medium" title={info.from}>{info.from}</dd></div>
      <div class="px-4 py-2"><dt class="text-xs text-ink-3">Terkirim hari ini</dt><dd class="text-sm font-semibold tabular-nums">{info.sent_today ?? 0}</dd></div>
      <div class="px-4 py-2"><dt class="text-xs text-ink-3">Antre</dt><dd class="text-sm font-semibold tabular-nums">{info.queue?.queued ?? 0}</dd></div>
      <div class="px-4 py-2">
        <dt class="text-xs text-ink-3">Antrean tertua</dt>
        <dd class="text-sm font-semibold tabular-nums {info.queue?.oldest_age_seconds > 900 ? 'text-red-600 dark:text-red-400' : ''}">
          {info.queue?.oldest_age_seconds ? `${Math.round(info.queue.oldest_age_seconds / 60)} mnt` : '—'}
        </dd>
      </div>
    </dl>
  {:else}
    <p class="border-t border-line px-4 py-2 text-sm text-ink-3">Memuat…</p>
  {/if}

  {#if open}
    <form onsubmit={sendTest} class="border-t border-line bg-surface-2/40 px-4 py-3">
      <div class="grid gap-3 sm:grid-cols-2">
        <div>
          <label class="label" for="et-to">Alamat tujuan</label>
          <input id="et-to" type="email" class="input" bind:value={to} placeholder="nama@contoh.id" required />
        </div>
        <div>
          <label class="label" for="et-subj">Subject</label>
          <input id="et-subj" class="input" bind:value={subject} />
        </div>
        <div class="sm:col-span-2">
          <label class="label" for="et-text">Pesan</label>
          <input id="et-text" class="input" bind:value={text} required />
        </div>
      </div>
      <div class="mt-3 flex flex-wrap items-center gap-3">
        <button disabled={busy || !info?.reachable} class="btn btn-primary"><Icon name="send" size={14} />{busy ? 'Mengirim…' : 'Kirim email tes'}</button>
        <span class="hint">Langsung lewat SMTP, tanpa antrean. Batas 1 tes per 10 detik.</span>
      </div>
      {#if result}
        <p class="mt-2 text-sm {result.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-red-600 dark:text-red-400'}">{result.ok ? '✓' : '✕'} {result.msg}</p>
      {/if}
    </form>
  {/if}
</section>
