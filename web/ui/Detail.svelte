<script>
  import { confirmDialog } from './dialog.svelte.js'
  import { onMount } from 'svelte'
  import { api, fmtTime, BAR_ORDER } from './api.js'
  import Badge from './Badge.svelte'
  import Summary from './Summary.svelte'
  import Icon from './Icon.svelte'
  import SelectMenu from './SelectMenu.svelte'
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
  const CB_STYLE = { done: 'text-emerald-300', pending: 'text-cyan-300', failed: 'text-red-300' }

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
    if (
      confirmMsg &&
      !(await confirmDialog({
        title: confirmMsg.title,
        message: confirmMsg.message,
        confirmText: confirmMsg.ok,
        danger: confirmMsg.danger,
      }))
    )
      return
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
    read: 'text-emerald-300',
    delivered: 'text-emerald-300',
    sent: 'text-ink',
    failed: 'text-red-300',
    skipped: 'text-amber-300',
  }
  const DOT = { read: 'bg-emerald-400', delivered: 'bg-emerald-400', failed: 'bg-red-400', skipped: 'bg-amber-400' }
  const statusOptions = $derived([
    { value: '', label: 'Semua status' },
    { divider: true },
    ...BAR_ORDER.map((s) => ({ value: s, label: s, dot: DOT[s], hint: String(totals[s] ?? 0) })),
  ])
  const channelOptions = [
    { value: '', label: 'Semua channel' },
    { divider: true },
    { value: 'wa', label: 'WhatsApp' },
    { value: 'email', label: 'Email' },
  ]

  onMount(() => {
    load()
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  })
</script>

<a
  href={sessionStorage.getItem('historyHash') || '#/history'}
  class="link -ml-1 inline-flex min-h-10 items-center gap-1.5 px-1 text-sm"
>
  <Icon name="back" size={14} />Riwayat broadcast
</a>

{#if error}<p class="mt-4 rounded-md bg-red-400/10 px-3 py-2 text-sm text-red-300" role="alert">
    {error}. Data dicoba muat ulang tiap 4 detik.
  </p>{/if}
{#if !msg && !error}<p class="mt-6 text-sm text-ink-3" role="status">Memuat broadcast…</p>{/if}

{#if msg}
  <div class="mt-2 flex flex-wrap items-start justify-between gap-3">
    <div class="min-w-0">
      <div class="flex flex-wrap items-center gap-2.5">
        <h1 class="text-xl font-medium break-words sm:text-2xl">{msg.subject || 'Broadcast WhatsApp'}</h1>
        <Badge status={msg.status} />
      </div>
      <p class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-ink-3">
        <span class="mono break-all">{msg.id}</span>
        <span>{msg.source === 'ui' ? 'UI' : 'API'} · {msg.created_by || '–'}</span>
        <span>{fmtTime(msg.created_at)}</span>
        {#if msg.scheduled_at}<span class="inline-flex items-center gap-1 text-indigo-300">
            <Icon name="clock" size={12} />Dijadwalkan {fmtTime(msg.scheduled_at)}
          </span>{/if}
      </p>
    </div>
    <div class="flex w-full flex-wrap gap-2 sm:w-auto">
      {#if hasFailed}<button
          disabled={busy}
          onclick={() =>
            act(`/api/v1/messages/${id}/retry-failed`, {
              title: 'Kirim ulang yang gagal?',
              message: 'Semua delivery berstatus gagal akan dimasukkan kembali ke antrean.',
              ok: 'Kirim ulang',
            })}
          class="btn btn-secondary"
        >
          <Icon name="refresh" size={14} />Kirim ulang yang gagal
        </button>{/if}
      {#if hasQueued}<button
          disabled={busy}
          onclick={() =>
            act(`/api/v1/messages/${id}/cancel`, {
              title: 'Batalkan antrean?',
              message: 'Semua delivery yang masih antre akan dibatalkan.',
              ok: 'Batalkan antrean',
              danger: true,
            })}
          class="btn btn-danger"
        >
          Batalkan antrean
        </button>{/if}
    </div>
  </div>

  <div class="mt-4 grid gap-3 lg:grid-cols-3">
    <div class="card max-h-72 overflow-y-auto p-4 lg:col-span-2">
      <h2 class="mb-2 text-xs font-medium text-ink-3">Isi pesan</h2>
      {#if msg.template_id}<p class="mb-2 text-xs text-ink-3">
          Dari template <span class="font-mono">{msg.template_id}</span>{msg.format === 'html' ? ' · email HTML' : ''}
        </p>{/if}
      <pre class="font-sans text-sm leading-relaxed break-words whitespace-pre-wrap text-ink-2">{msg.body}</pre>
      {#if msg.wa_body}
        <h3 class="mt-4 mb-1 flex items-center gap-1.5 text-xs font-medium text-ink-3">
          <Icon name="chat" size={12} />Khusus WhatsApp
        </h3>
        <pre class="font-sans text-sm leading-relaxed break-words whitespace-pre-wrap text-ink-2">{msg.wa_body}</pre>
      {/if}
      {#if msg.attachments?.length}
        <h3 class="mt-4 mb-2 flex items-center gap-1.5 text-xs font-medium text-ink-3">
          <Icon name="clip" size={12} />{msg.attachments.length} lampiran
        </h3>
        <div class="flex flex-wrap gap-2">
          {#each msg.attachments as f (f.id)}
            <a
              href="/api/v1/files/{f.id}/content"
              download={f.name}
              title="Unduh {f.name}"
              class="group inline-flex max-w-full items-center gap-2.5 rounded-md border border-line px-2.5 py-2 text-sm transition hover:border-line-2 hover:bg-surface-2 sm:max-w-72"
            >
              <span
                class="grid h-8 w-7 shrink-0 place-items-center rounded bg-surface-2 text-[9px] font-bold text-ink-2"
              >
                {fileExt(f.name)}
              </span>
              <span class="min-w-0">
                <span class="block truncate font-medium">{f.name}</span><span class="block text-xs text-ink-3">
                  {fmtSize(f.size)}
                </span>
              </span>
              <span class="text-ink-3 group-hover:text-ink"><Icon name="download" size={15} /></span>
            </a>
          {/each}
        </div>
      {/if}
    </div>
    <div class="card p-4">
      <h2 class="mb-2 text-xs font-medium text-ink-3">Progres per kanal</h2>
      <Summary counts={msg.counts} />
    </div>
  </div>

  {#if cb}
    <div class="card mt-3 p-4">
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-sm">
        <span class="inline-flex items-center gap-1.5 text-xs font-medium text-ink-3">
          <Icon name="webhook" size={13} />Callback
        </span>
        <span class="min-w-0 truncate font-mono text-xs text-ink-2" title={cb.callback_url}>{cb.callback_url}</span>
        <span class="flex items-center gap-3 text-xs sm:ml-auto">
          {#each ['done', 'pending', 'failed'] as k}<span>
              <b class="tabular-nums {CB_STYLE[k]}">{cb.counts?.[k] ?? 0}</b> <span class="text-ink-3">{k}</span>
            </span>{/each}
        </span>
        {#if cb.counts?.failed}<button
            disabled={busy}
            onclick={() => act(`/api/v1/messages/${id}/callbacks/retry`)}
            class="btn btn-secondary text-xs"
          >
            <Icon name="refresh" size={13} />Kirim ulang
          </button>{/if}
        <button
          onclick={() => {
            cbOpen = !cbOpen
            load()
          }}
          aria-expanded={cbOpen}
          class="act min-h-9 text-xs"
        >
          {cbOpen ? 'Sembunyikan' : 'Riwayat'}
        </button>
      </div>
      {#if cbOpen}
        <div class="mt-3 max-h-72 overflow-auto rounded-md border border-line">
          <table class="w-full text-xs">
            <thead class="sticky top-0 bg-surface-2">
              <tr>
                <th class="th">Waktu</th><th class="th">Event</th><th class="th">Status</th><th class="th">Coba</th><th
                  class="th"
                >
                  Respons
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-line">
              {#each cb.items as c (c.id)}
                <tr title={JSON.stringify(c.payload)}>
                  <td class="td whitespace-nowrap text-ink-2">{fmtTime(c.created_at)}</td>
                  <td class="td font-mono">{c.event}</td>
                  <td class="td font-medium {CB_STYLE[c.status]}">{c.status}</td>
                  <td class="td tabular-nums">{c.attempt_count}</td>
                  <td class="td max-w-xs truncate text-ink-3" title={c.last_error}>
                    {c.response_code || ''}
                    {c.last_error || ''}{#if c.status === 'pending' && c.next_attempt_at}
                      · berikutnya {fmtTime(c.next_attempt_at)}{/if}
                  </td>
                </tr>
              {:else}
                <tr>
                  <td colspan="5" class="px-3 py-4 text-center text-ink-3">
                    Belum ada callback terkirim. Event muncul saat status penerima berubah.
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </div>
  {/if}

  <div class="mt-3 flex flex-wrap gap-1.5">
    {#each BAR_ORDER as s}
      <div
        class="flex items-baseline gap-1.5 rounded-md border border-line px-2.5 py-1 {totals[s] ? '' : 'opacity-60'}"
      >
        <span class="text-sm font-medium tabular-nums {TILE[s] ?? 'text-ink'}">{totals[s] ?? 0}</span>
        <span class="text-xs text-ink-3">{s}</span>
      </div>
    {/each}
  </div>

  <div class="mt-6 mb-3 flex flex-wrap items-center gap-2">
    <h2 class="mr-2 w-full text-sm font-medium sm:w-auto">
      Penerima <span class="font-normal text-ink-3 tabular-nums">{total}</span>
    </h2>
    <div class="min-w-0 flex-1 sm:flex-none">
      <SelectMenu
        label="Filter status"
        options={statusOptions}
        value={status}
        onchange={(v) => {
          status = v
          offset = 0
          load()
        }}
      />
    </div>
    <div class="min-w-0 flex-1 sm:flex-none">
      <SelectMenu
        label="Filter kanal"
        align="right"
        options={channelOptions}
        value={channel}
        onchange={(v) => {
          channel = v
          offset = 0
          load()
        }}
      />
    </div>
  </div>

  <!-- ponsel: satu blok per penerima -->
  <ul class="card divide-y divide-line lg:hidden">
    {#each rows as d (d.id)}
      <li class="px-4 py-3 text-sm">
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <p class="truncate font-medium text-ink">{d.name || d.address}</p>
            {#if d.name}<p class="truncate text-xs text-ink-3">{d.address}</p>{/if}
          </div>
          <Badge status={d.status} />
        </div>
        <p class="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-ink-3">
          <span class="inline-flex items-center gap-1">
            <Icon name={d.channel === 'wa' ? 'chat' : 'mail'} size={12} />{d.channel === 'wa' ? 'WhatsApp' : 'Email'}
          </span>
          <span>· {d.attempt_count}× coba</span>
          {#if d.read_at}<span>· dibaca {fmtTime(d.read_at)}</span>{:else if d.delivered_at}<span>
              · diterima {fmtTime(d.delivered_at)}
            </span>{:else if d.sent_at}<span>
              · terkirim {fmtTime(d.sent_at)}
            </span>{:else if d.next_attempt_at && d.status === 'queued'}<span>
              · jadwal {fmtTime(d.next_attempt_at)}
            </span>{/if}
          {#if d.bounce}<span class={d.bounce === 'hard' ? 'text-red-300' : 'text-amber-300'}>
              · bounce {d.bounce}
            </span>{/if}
        </p>
        {#if d.last_error}<p class="mt-1 text-xs break-words text-red-300">{d.last_error}</p>{/if}
        {#if d.status === 'failed'}<button
            disabled={busy}
            onclick={() => act(`/api/v1/deliveries/${d.id}/retry`)}
            class="btn btn-secondary mt-2 text-xs"
          >
            <Icon name="refresh" size={13} />Kirim ulang
          </button>{/if}
      </li>
    {:else}
      <li class="px-4 py-6 text-center text-sm text-ink-3">Tidak ada penerima dengan filter ini.</li>
    {/each}
  </ul>

  <div class="card hidden overflow-hidden lg:block">
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="bg-surface-2">
          <tr>
            <th class="th">Penerima</th><th class="th">Channel</th><th class="th">Status</th><th class="th">Coba</th><th
              class="th"
            >
              Waktu
            </th><th class="th">Keterangan</th><th class="th"><span class="sr-only">Aksi</span></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-line">
          {#each rows as d (d.id)}
            <tr class="hover:bg-surface-2">
              <td class="td">
                <span class="font-medium text-ink">{d.name || '–'}</span>
                <span class="text-xs text-ink-3">{d.address}</span>
              </td>
              <td class="td">
                <span class="inline-flex items-center gap-1.5 text-ink-2">
                  <Icon name={d.channel === 'wa' ? 'chat' : 'mail'} size={14} />{d.channel === 'wa'
                    ? 'WhatsApp'
                    : 'Email'}
                </span>
              </td>
              <td class="td">
                <Badge status={d.status} />{#if d.bounce}<span
                    class="ml-1 rounded px-1 text-[10px] font-medium {d.bounce === 'hard'
                      ? 'bg-red-400/10 text-red-300'
                      : 'bg-amber-400/10 text-amber-300'}"
                    title="Bounce {d.bounce} {d.bounced_at ? fmtTime(d.bounced_at) : ''}"
                  >
                    bounce {d.bounce}
                  </span>{/if}
              </td>
              <td class="td text-ink-2 tabular-nums">{d.attempt_count}</td>
              <td class="td text-xs whitespace-nowrap text-ink-2">
                {#if d.read_at}Dibaca {fmtTime(d.read_at)}{:else if d.delivered_at}Diterima {fmtTime(
                    d.delivered_at,
                  )}{:else if d.sent_at}Terkirim {fmtTime(
                    d.sent_at,
                  )}{:else if d.next_attempt_at && d.status === 'queued'}Jadwal {fmtTime(
                    d.next_attempt_at,
                  )}{:else}–{/if}
              </td>
              <td class="td max-w-xs truncate text-xs text-ink-3" title={d.last_error}>{d.last_error || ''}</td>
              <td class="td text-right">
                {#if d.status === 'failed'}<button
                    disabled={busy}
                    onclick={() => act(`/api/v1/deliveries/${d.id}/retry`)}
                    class="act text-xs"
                  >
                    Kirim ulang
                  </button>{/if}
              </td>
            </tr>
          {:else}
            <tr>
              <td colspan="7" class="px-4 py-6 text-center text-sm text-ink-3">
                Tidak ada penerima dengan filter ini.
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  {#if total > PAGE}
    <div class="mt-4 flex flex-wrap items-center justify-between gap-3 text-sm text-ink-2">
      <span class="tabular-nums">{offset + 1}–{Math.min(offset + PAGE, total)} dari {total}</span>
      <div class="flex gap-2">
        <button
          disabled={offset === 0}
          onclick={() => {
            offset -= PAGE
            load()
          }}
          class="btn btn-secondary"
        >
          Sebelumnya
        </button>
        <button
          disabled={offset + PAGE >= total}
          onclick={() => {
            offset += PAGE
            load()
          }}
          class="btn btn-secondary"
        >
          Berikutnya
        </button>
      </div>
    </div>
  {/if}
{/if}
