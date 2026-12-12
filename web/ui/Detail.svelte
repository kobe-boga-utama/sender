<script>
  import { confirmDialog } from './dialog.svelte.js'
  import { onMount } from 'svelte'
  import { api, fmtTime, BAR_ORDER } from './api.js'
  import Badge from './Badge.svelte'
  import Summary from './Summary.svelte'
  import Icon from './Icon.svelte'
  import { fmtSize, fileExt } from './format.js'

  let { id } = $props()
  const PAGE = 100
  let msg = $state(null)
  let rows = $state([])
  let total = $state(0)
  let offset = $state(0)
  let status = $state('')
  let channel = $state('')
  let error = $state('')
  let busy = $state(false)
  let cb = $state(null) // { callback_url, counts, items }
  let cbOpen = $state(false)
  const CB_STYLE = { done: 'text-emerald-600 dark:text-emerald-400', pending: 'text-sky-600 dark:text-sky-400', failed: 'text-red-600 dark:text-red-400' }

  async function load() {
    try {
      const q = new URLSearchParams({ limit: PAGE, offset })
      if (status) q.set('status', status)
      if (channel) q.set('channel', channel)
      const [m, d] = await Promise.all([api(`/api/v1/messages/${id}`), api(`/api/v1/messages/${id}/deliveries?${q}`)])
      msg = m
      rows = d.items
      total = d.total
      error = ''
      if (m.callback_url) cb = await api(`/api/v1/messages/${id}/callbacks?limit=${cbOpen ? 50 : 1}`)
    } catch (e) {
      error = e.message
    }
  }

  async function act(path, confirmMsg) {
    if (confirmMsg && !(await confirmDialog({ title: confirmMsg.title, message: confirmMsg.message, confirmText: confirmMsg.ok, danger: confirmMsg.danger }))) return
    busy = true
    try {
      await api(path, { method: 'POST' })
      await load()
    } catch (e) {
      error = e.message
    }
    busy = false
  }

  // total per status lintas channel
  const totals = $derived.by(() => {
    const t = {}
    for (const by of Object.values(msg?.counts ?? {})) for (const [s, n] of Object.entries(by)) t[s] = (t[s] ?? 0) + n
    return t
  })
  const hasFailed = $derived(!!totals.failed)
  const hasQueued = $derived(!!totals.queued)
  const TILE = {
    read: 'text-emerald-600 dark:text-emerald-400', delivered: 'text-emerald-600 dark:text-emerald-400',
    sent: 'text-blue-600 dark:text-blue-400', failed: 'text-red-600 dark:text-red-400', skipped: 'text-amber-600 dark:text-amber-400',
  }

  onMount(() => {
    load()
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  })
</script>

<a href={sessionStorage.getItem('historyHash') || '#/history'} class="link inline-flex items-center gap-1.5 text-sm"><Icon name="back" size={14} />Riwayat broadcast</a>

{#if error}<p class="mt-4 rounded-lg bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400">{error}</p>{/if}

{#if msg}
  <div class="mt-2 flex flex-wrap items-start justify-between gap-3">
    <div class="min-w-0">
      <div class="flex flex-wrap items-center gap-2.5">
        <h1 class="text-xl font-semibold tracking-tight">{msg.subject || 'Broadcast WhatsApp'}</h1>
        <Badge status={msg.status} />
      </div>
      <p class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-ink-3">
        <span class="font-mono">{msg.id}</span>
        <span>{msg.source === 'ui' ? 'UI' : 'API'} · {msg.created_by || '—'}</span>
        <span>{fmtTime(msg.created_at)}</span>
        {#if msg.scheduled_at}<span class="inline-flex items-center gap-1 text-violet-600 dark:text-violet-400"><Icon name="clock" size={12} />Dijadwalkan {fmtTime(msg.scheduled_at)}</span>{/if}
      </p>
    </div>
    <div class="flex gap-2">
      {#if hasFailed}<button disabled={busy} onclick={() => act(`/api/v1/messages/${id}/retry-failed`, { title: 'Kirim ulang yang gagal?', message: 'Semua delivery berstatus gagal akan dimasukkan kembali ke antrean.', ok: 'Kirim ulang' })} class="btn btn-secondary"><Icon name="refresh" size={14} />Kirim ulang yang gagal</button>{/if}
      {#if hasQueued}<button disabled={busy} onclick={() => act(`/api/v1/messages/${id}/cancel`, { title: 'Batalkan antrean?', message: 'Semua delivery yang masih antre akan dibatalkan.', ok: 'Batalkan antrean', danger: true })} class="btn btn-danger">Batalkan antrean</button>{/if}
    </div>
  </div>

  <div class="mt-3 grid gap-3 lg:grid-cols-3">
    <div class="card max-h-56 overflow-y-auto p-3 lg:col-span-2">
      <h2 class="mb-2 text-xs font-medium tracking-wide text-ink-3 uppercase">Isi pesan</h2>
      {#if msg.template_id}<p class="mb-2 text-xs text-ink-3">Dari template <span class="font-mono">{msg.template_id}</span>{msg.format === 'html' ? ' · email HTML' : ''}</p>{/if}
      <pre class="font-sans text-sm leading-relaxed whitespace-pre-wrap text-ink">{msg.body}</pre>
      {#if msg.wa_body}
        <h3 class="mt-4 mb-1 flex items-center gap-1.5 text-xs font-medium text-ink-3"><Icon name="chat" size={12} />Khusus WhatsApp</h3>
        <pre class="font-sans text-sm leading-relaxed whitespace-pre-wrap text-ink">{msg.wa_body}</pre>
      {/if}
      {#if msg.attachments?.length}
        <h3 class="mt-4 mb-2 flex items-center gap-1.5 text-xs font-medium text-ink-3"><Icon name="clip" size={12} />{msg.attachments.length} lampiran</h3>
        <div class="flex flex-wrap gap-2">
          {#each msg.attachments as f (f.id)}
            <a href="/api/v1/files/{f.id}/content" download={f.name} title="Unduh {f.name}"
              class="group inline-flex max-w-72 items-center gap-2.5 rounded-lg border border-line px-2.5 py-2 text-sm transition hover:border-brand hover:bg-brand-soft/40">
              <span class="grid h-8 w-7 shrink-0 place-items-center rounded bg-surface-2 text-[9px] font-bold text-ink-2">{fileExt(f.name)}</span>
              <span class="min-w-0"><span class="block truncate font-medium">{f.name}</span><span class="block text-xs text-ink-3">{fmtSize(f.size)}</span></span>
              <span class="text-ink-3 group-hover:text-brand"><Icon name="download" size={15} /></span>
            </a>
          {/each}
        </div>
      {/if}
    </div>
    <div class="card p-3"><h2 class="mb-2 text-xs font-medium tracking-wide text-ink-3 uppercase">Progres</h2><Summary counts={msg.counts} /></div>
  </div>

  {#if cb}
    <div class="card mt-3 p-3">
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-sm">
        <span class="inline-flex items-center gap-1.5 text-xs font-medium tracking-wide text-ink-3 uppercase"><Icon name="webhook" size={13} />Callback</span>
        <span class="min-w-0 truncate font-mono text-xs text-ink-2" title={cb.callback_url}>{cb.callback_url}</span>
        <span class="ml-auto flex items-center gap-3 text-xs">
          {#each ['done', 'pending', 'failed'] as k}<span><b class="tabular-nums {CB_STYLE[k]}">{cb.counts?.[k] ?? 0}</b> <span class="text-ink-3">{k}</span></span>{/each}
        </span>
        {#if cb.counts?.failed}<button disabled={busy} onclick={() => act(`/api/v1/messages/${id}/callbacks/retry`)} class="btn btn-secondary py-1 text-xs"><Icon name="refresh" size={13} />Kirim ulang</button>{/if}
        <button onclick={() => { cbOpen = !cbOpen; load() }} class="text-xs font-medium text-brand hover:underline">{cbOpen ? 'Sembunyikan' : 'Riwayat'}</button>
      </div>
      {#if cbOpen}
        <div class="mt-2 max-h-72 overflow-auto rounded-lg border border-line">
          <table class="w-full text-xs">
            <thead class="sticky top-0 bg-surface-2"><tr><th class="th">Waktu</th><th class="th">Event</th><th class="th">Status</th><th class="th">Coba</th><th class="th">Respons</th></tr></thead>
            <tbody class="divide-y divide-line">
              {#each cb.items as c (c.id)}
                <tr title={JSON.stringify(c.payload)}>
                  <td class="td whitespace-nowrap text-ink-2">{fmtTime(c.created_at)}</td>
                  <td class="td font-mono">{c.event}</td>
                  <td class="td font-medium {CB_STYLE[c.status]}">{c.status}</td>
                  <td class="td tabular-nums">{c.attempt_count}</td>
                  <td class="td max-w-xs truncate text-ink-3" title={c.last_error}>{c.response_code || ''} {c.last_error || ''}{#if c.status === 'pending' && c.next_attempt_at} · berikutnya {fmtTime(c.next_attempt_at)}{/if}</td>
                </tr>
              {:else}
                <tr><td colspan="5" class="px-3 py-4 text-center text-ink-3">Belum ada event.</td></tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </div>
  {/if}

  <div class="mt-3 flex flex-wrap gap-1.5">
    {#each BAR_ORDER as s}
      <div class="card flex items-baseline gap-1.5 px-2.5 py-1 {totals[s] ? '' : 'opacity-50'}">
        <span class="text-sm font-semibold tabular-nums {TILE[s] ?? ''}">{totals[s] ?? 0}</span>
        <span class="text-xs text-ink-3">{s}</span>
      </div>
    {/each}
  </div>

  <div class="mt-4 mb-2 flex flex-wrap items-center gap-2">
    <h2 class="mr-2 text-sm font-semibold">Penerima <span class="font-normal text-ink-3 tabular-nums">· {total}</span></h2>
    <select bind:value={status} onchange={() => { offset = 0; load() }} class="input w-auto py-1.5">
      <option value="">Semua status</option>
      {#each BAR_ORDER as s}<option>{s}</option>{/each}
    </select>
    <select bind:value={channel} onchange={() => { offset = 0; load() }} class="input w-auto py-1.5">
      <option value="">Semua channel</option><option value="wa">WhatsApp</option><option value="email">Email</option>
    </select>
  </div>

  <div class="card overflow-hidden">
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="bg-surface-2/60"><tr><th class="th">Penerima</th><th class="th">Channel</th><th class="th">Status</th><th class="th">Coba</th><th class="th">Waktu</th><th class="th">Keterangan</th><th class="th"></th></tr></thead>
        <tbody class="divide-y divide-line">
          {#each rows as d (d.id)}
            <tr class="hover:bg-surface-2/50">
              <td class="td"><span class="font-medium">{d.name || '—'}</span> <span class="text-xs text-ink-3">{d.address}</span></td>
              <td class="td"><span class="inline-flex items-center gap-1.5 text-ink-2"><Icon name={d.channel === 'wa' ? 'chat' : 'mail'} size={14} />{d.channel === 'wa' ? 'WhatsApp' : 'Email'}</span></td>
              <td class="td"><Badge status={d.status} />{#if d.bounce}<span class="ml-1 rounded px-1 text-[10px] font-medium {d.bounce === 'hard' ? 'bg-red-500/10 text-red-700 dark:text-red-300' : 'bg-amber-500/10 text-amber-700 dark:text-amber-300'}" title="Bounce {d.bounce} {d.bounced_at ? fmtTime(d.bounced_at) : ''}">bounce {d.bounce}</span>{/if}</td>
              <td class="td text-ink-2 tabular-nums">{d.attempt_count}</td>
              <td class="td text-xs whitespace-nowrap text-ink-2">
                {#if d.read_at}Dibaca {fmtTime(d.read_at)}{:else if d.delivered_at}Diterima {fmtTime(d.delivered_at)}{:else if d.sent_at}Terkirim {fmtTime(d.sent_at)}{:else if d.next_attempt_at && d.status === 'queued'}Jadwal {fmtTime(d.next_attempt_at)}{:else}—{/if}
              </td>
              <td class="td max-w-xs truncate text-xs text-ink-3" title={d.last_error}>{d.last_error || ''}</td>
              <td class="td text-right">{#if d.status === 'failed'}<button disabled={busy} onclick={() => act(`/api/v1/deliveries/${d.id}/retry`)} class="text-xs font-medium text-brand hover:underline">Kirim ulang</button>{/if}</td>
            </tr>
          {:else}
            <tr><td colspan="7" class="px-4 py-6 text-center text-sm text-ink-3">Tidak ada delivery.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  {#if total > PAGE}
    <div class="mt-3 flex items-center justify-between text-sm text-ink-2">
      <span class="tabular-nums">{offset + 1}–{Math.min(offset + PAGE, total)} dari {total}</span>
      <div class="flex gap-2">
        <button disabled={offset === 0} onclick={() => { offset -= PAGE; load() }} class="btn btn-secondary py-1.5">Sebelumnya</button>
        <button disabled={offset + PAGE >= total} onclick={() => { offset += PAGE; load() }} class="btn btn-secondary py-1.5">Berikutnya</button>
      </div>
    </div>
  {/if}
{/if}
