<script>
  // Audit log: siapa melakukan apa dan kapan (operator UI, aplikasi lewat API key, publik, sistem).
  import { onMount } from 'svelte'
  import { api, fmtTime } from './api.js'
  import Icon from './Icon.svelte'

  const PAGE = 50
  const SOURCES = { ui: 'UI', api: 'API', public: 'Publik', system: 'Sistem' }
  const SRC_STYLE = {
    ui: 'bg-brand-soft text-brand',
    api: 'bg-sky-500/10 text-sky-700 dark:text-sky-300',
    public: 'bg-amber-500/10 text-amber-700 dark:text-amber-300',
    system: 'bg-slate-500/10 text-slate-600 dark:text-slate-300',
  }
  // label aksi; aksi yang tidak dikenal ditampilkan apa adanya
  const LABEL = {
    'login': 'Login', 'login.failed': 'Login gagal', 'logout': 'Logout',
    'message.create': 'Buat broadcast', 'message.cancel': 'Batalkan broadcast', 'message.retry_failed': 'Kirim ulang yang gagal',
    'delivery.retry': 'Kirim ulang delivery', 'callback.retry': 'Kirim ulang callback',
    'template.create': 'Buat template', 'template.update': 'Ubah template', 'template.delete': 'Hapus template',
    'apikey.create': 'Buat API key', 'apikey.revoke': 'Cabut API key', 'apikey.reveal': 'Salin API key',
    'contact.create': 'Tambah kontak', 'contact.update': 'Ubah kontak', 'contact.delete': 'Hapus kontak',
    'contact.import': 'Impor kontak', 'contact.export': 'Ekspor kontak',
    'contact.bulk_delete': 'Hapus kontak massal', 'contact.bulk_tag': 'Tambah tag massal', 'contact.bulk_untag': 'Lepas tag massal',
    'optout.add': 'Blokir alamat', 'optout.remove': 'Izinkan alamat lagi', 'optout.unsubscribe': 'Unsubscribe',
    'optout.stop': 'Balasan STOP', 'optout.bounce': 'Hard bounce',
    'settings.update': 'Ubah pengaturan', 'waha.session_create': 'Buat sesi WA', 'waha.session_start': 'Jalankan sesi WA',
    'waha.session_delete': 'Hapus sesi WA', 'waha.test_send': 'Tes kirim WA', 'email.test_send': 'Tes kirim email',
    'wa.groups_sync': 'Sync grup WA',
  }
  const danger = (a) => /delete|revoke|failed|bounce|cancel/.test(a)

  let items = $state([])
  let total = $state(0)
  let actions = $state([])
  let retention = $state(0)
  let action = $state('')
  let source = $state('')
  let q = $state('')
  let offset = $state(0)
  let loaded = $state(false)
  let error = $state('')
  let open = $state(null)

  let seq = 0
  async function load() {
    const my = ++seq
    const p = new URLSearchParams({ limit: PAGE, offset })
    if (action) p.set('action', action)
    if (source) p.set('source', source)
    if (q.trim()) p.set('q', q.trim())
    try {
      const r = await api(`/api/ui/audit?${p}`)
      if (my !== seq) return
      items = r.items ?? []
      total = r.total
      actions = r.actions ?? []
      retention = r.retention_days ?? 0
      error = ''
    } catch (e) {
      error = e.message
    }
    loaded = true
  }
  onMount(load)
  let t
  const reload = () => {
    clearTimeout(t)
    t = setTimeout(() => {
      offset = 0
      load()
    }, 200)
  }
  // grup aksi (prefiks) untuk filter: "apikey." mencakup create/revoke/reveal
  const groups = $derived([...new Set(actions.filter((a) => a.includes('.')).map((a) => a.split('.')[0] + '.'))])
</script>

<div class="mb-3">
  <h1 class="text-xl font-semibold tracking-tight">Audit log</h1>
  <p class="mt-1 text-sm text-ink-2">
    Jejak aksi operator UI, aplikasi (API key), penerima (unsubscribe/STOP), dan sistem (bounce).
    {#if retention}Disimpan {retention} hari (<span class="font-mono">AUDIT_TTL_DAYS</span>).{/if}
  </p>
</div>

<div class="mb-3 flex flex-wrap items-center gap-2">
  <div class="relative min-w-56 flex-1">
    <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3"><Icon name="search" size={15} /></span>
    <input class="input pl-9" placeholder="Cari pelaku, target, detail…" bind:value={q} oninput={reload} aria-label="Cari" />
  </div>
  <select class="input w-auto" bind:value={action} onchange={reload} aria-label="Aksi">
    <option value="">Semua aksi</option>
    {#each groups as g}<option value={g}>{g}*</option>{/each}
    {#each actions as a}<option value={a}>{LABEL[a] ?? a}</option>{/each}
  </select>
  <select class="input w-auto" bind:value={source} onchange={reload} aria-label="Sumber">
    <option value="">Semua sumber</option>
    {#each Object.entries(SOURCES) as [k, l]}<option value={k}>{l}</option>{/each}
  </select>
</div>

{#if error}<p class="mb-3 rounded-lg bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400">{error}</p>{/if}

<div class="card overflow-hidden">
  {#if items.length}
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="bg-surface-2/60"><tr><th class="th">Waktu</th><th class="th">Pelaku</th><th class="th">Aksi</th><th class="th">Target</th><th class="th">IP</th><th class="th"></th></tr></thead>
        <tbody class="divide-y divide-line">
          {#each items as e (e.id)}
            <tr class="hover:bg-surface-2/50">
              <td class="td text-xs whitespace-nowrap text-ink-2" title={e.created_at}>{fmtTime(e.created_at)}</td>
              <td class="td whitespace-nowrap">
                <span class="mr-1.5 rounded px-1.5 py-px text-[10px] font-medium {SRC_STYLE[e.source] ?? ''}">{SOURCES[e.source] ?? e.source}</span>
                <span class="font-medium">{e.actor}</span>
              </td>
              <td class="td whitespace-nowrap {danger(e.action) ? 'text-red-700 dark:text-red-300' : ''}">
                {LABEL[e.action] ?? e.action}
                <span class="ml-1 font-mono text-[10px] text-ink-3">{e.action}</span>
              </td>
              <td class="td max-w-56 truncate font-mono text-xs" title={e.target}>
                {#if e.action.startsWith('message.') && e.target}<a class="link" href="#/m/{e.target}">{e.target.slice(0, 8)}…</a>{:else}{e.target || '—'}{/if}
              </td>
              <td class="td font-mono text-xs text-ink-3">{e.ip || '—'}</td>
              <td class="td text-right">
                {#if e.detail}<button class="text-xs font-medium text-brand hover:underline" onclick={() => (open = open === e.id ? null : e.id)}>{open === e.id ? 'Tutup' : 'Detail'}</button>{/if}
              </td>
            </tr>
            {#if open === e.id}
              <tr><td colspan="6" class="bg-surface-2/40 px-3 py-2"><pre class="overflow-x-auto font-mono text-xs whitespace-pre-wrap text-ink-2">{JSON.stringify(e.detail, null, 2)}</pre></td></tr>
            {/if}
          {/each}
        </tbody>
      </table>
    </div>
  {:else}
    <div class="grid place-items-center gap-2 px-4 py-14 text-center">
      <span class="grid size-11 place-items-center rounded-full bg-surface-2 text-ink-3"><Icon name="shield" size={20} /></span>
      <p class="text-sm font-medium">{loaded ? 'Belum ada catatan' : 'Memuat…'}</p>
    </div>
  {/if}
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
