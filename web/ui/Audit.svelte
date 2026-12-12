<script>
  // Audit log: siapa melakukan apa dan kapan (operator UI, aplikasi lewat API key, publik, sistem).
  import { onMount } from 'svelte'
  import { api, fmtTime } from './api.js'
  import Icon from './Icon.svelte'
  import SelectMenu from './SelectMenu.svelte'

  const PAGE = 50
  const SOURCES = { ui: 'UI', api: 'API', public: 'Publik', system: 'Sistem' }
  const SRC_STYLE = {
    ui: 'bg-white/8 text-ink',
    api: 'bg-cyan-400/10 text-cyan-300',
    public: 'bg-amber-400/10 text-amber-300',
    system: 'bg-white/5 text-ink-2',
  }
  const SRC_DOT = { ui: 'bg-white/70', api: 'bg-cyan-400', public: 'bg-amber-400', system: 'bg-white/30' }
  // label aksi; aksi yang tidak dikenal ditampilkan apa adanya
  const LABEL = {
    login: 'Login',
    'login.failed': 'Login gagal',
    logout: 'Logout',
    'message.create': 'Buat broadcast',
    'message.cancel': 'Batalkan broadcast',
    'message.retry_failed': 'Kirim ulang yang gagal',
    'delivery.retry': 'Kirim ulang delivery',
    'callback.retry': 'Kirim ulang callback',
    'template.create': 'Buat template',
    'template.update': 'Ubah template',
    'template.delete': 'Hapus template',
    'apikey.create': 'Buat API key',
    'apikey.revoke': 'Cabut API key',
    'apikey.reveal': 'Salin API key',
    'contact.create': 'Tambah kontak',
    'contact.update': 'Ubah kontak',
    'contact.delete': 'Hapus kontak',
    'contact.import': 'Impor kontak',
    'contact.export': 'Ekspor kontak',
    'contact.bulk_delete': 'Hapus kontak massal',
    'contact.bulk_tag': 'Tambah tag massal',
    'contact.bulk_untag': 'Lepas tag massal',
    'optout.add': 'Blokir alamat',
    'optout.remove': 'Izinkan alamat lagi',
    'optout.unsubscribe': 'Unsubscribe',
    'optout.stop': 'Balasan STOP',
    'optout.bounce': 'Hard bounce',
    'settings.update': 'Ubah pengaturan',
    'waha.session_create': 'Buat sesi WA',
    'waha.session_start': 'Jalankan sesi WA',
    'waha.session_delete': 'Hapus sesi WA',
    'waha.test_send': 'Tes kirim WA',
    'email.test_send': 'Tes kirim email',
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
  const actionOptions = $derived([
    { value: '', label: 'Semua aksi' },
    ...(groups.length ? [{ divider: true }, ...groups.map((g) => ({ value: g, label: `Semua ${g}*` }))] : []),
    ...(actions.length
      ? [{ divider: true }, ...actions.map((a) => ({ value: a, label: LABEL[a] ?? a, hint: LABEL[a] ? a : '' }))]
      : []),
  ])
  const sourceOptions = [
    { value: '', label: 'Semua sumber' },
    { divider: true },
    ...Object.entries(SOURCES).map(([k, l]) => ({ value: k, label: l, dot: SRC_DOT[k] })),
  ]
</script>

<div class="mb-4 sm:mb-6">
  <h1 class="text-xl font-medium sm:text-2xl">Audit log</h1>
  <p class="mt-1 max-w-2xl text-sm text-ink-3">
    Jejak aksi operator UI, aplikasi (API key), penerima (unsubscribe/STOP), dan sistem (bounce).
    {#if retention}Disimpan {retention} hari (<span class="font-mono">AUDIT_TTL_DAYS</span>).{/if}
  </p>
</div>

<div class="mb-3 flex flex-wrap items-center gap-2">
  <div class="relative w-full min-w-0 sm:w-auto sm:min-w-56 sm:flex-1">
    <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3">
      <Icon name="search" size={15} />
    </span>
    <input
      class="input pl-9"
      placeholder="Cari pelaku, target, detail…"
      bind:value={q}
      oninput={reload}
      aria-label="Cari"
    />
  </div>
  <div class="min-w-0 flex-1 sm:flex-none">
    <SelectMenu
      label="Aksi"
      options={actionOptions}
      value={action}
      onchange={(v) => {
        action = v
        reload()
      }}
    />
  </div>
  <div class="min-w-0 flex-1 sm:flex-none">
    <SelectMenu
      label="Sumber"
      align="right"
      options={sourceOptions}
      value={source}
      onchange={(v) => {
        source = v
        reload()
      }}
    />
  </div>
</div>

{#if error}<p class="mb-3 rounded-md bg-red-400/10 px-3 py-2 text-sm text-red-300" role="alert">
    Audit log gagal dimuat: {error}.
  </p>{/if}

<div class="card overflow-hidden">
  {#if items.length}
    <!-- ponsel: satu blok per catatan -->
    <ul class="divide-y divide-line lg:hidden">
      {#each items as e (e.id)}
        <li class="px-4 py-3 text-sm">
          <div class="flex items-start justify-between gap-3">
            <p class="min-w-0 font-medium {danger(e.action) ? 'text-red-300' : 'text-ink'}">
              {LABEL[e.action] ?? e.action}
            </p>
            <span class="shrink-0 rounded px-1.5 py-px text-[10px] font-medium {SRC_STYLE[e.source] ?? ''}">
              {SOURCES[e.source] ?? e.source}
            </span>
          </div>
          <p class="mt-0.5 truncate text-xs text-ink-2">
            {e.actor}{#if e.target}
              · <span class="font-mono">{e.target}</span>{/if}
          </p>
          <p class="mt-0.5 text-xs text-ink-3">
            {fmtTime(e.created_at)}{#if e.ip}
              · <span class="font-mono">{e.ip}</span>{/if}
          </p>
          {#if e.detail || (e.action.startsWith('message.') && e.target)}
            <div class="mt-1 flex gap-4">
              {#if e.action.startsWith('message.') && e.target}<a
                  class="act inline-flex min-h-9 items-center text-xs"
                  href="#/m/{e.target}"
                >
                  Buka broadcast
                </a>{/if}
              {#if e.detail}<button
                  class="act min-h-9 text-xs"
                  aria-expanded={open === e.id}
                  onclick={() => (open = open === e.id ? null : e.id)}
                >
                  {open === e.id ? 'Tutup detail' : 'Detail'}
                </button>{/if}
            </div>
          {/if}
          {#if open === e.id}<pre
              class="mt-2 overflow-x-auto rounded-md bg-surface-2 p-2 font-mono text-xs whitespace-pre-wrap text-ink-2">{JSON.stringify(
                e.detail,
                null,
                2,
              )}</pre>{/if}
        </li>
      {/each}
    </ul>

    <div class="hidden overflow-x-auto lg:block">
      <table class="w-full text-sm">
        <thead class="bg-surface-2">
          <tr>
            <th class="th">Waktu</th><th class="th">Pelaku</th><th class="th">Aksi</th><th class="th">Target</th><th
              class="th"
            >
              IP
            </th><th class="th"><span class="sr-only">Aksi</span></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-line">
          {#each items as e (e.id)}
            <tr class="hover:bg-surface-2">
              <td class="td text-xs whitespace-nowrap text-ink-2" title={e.created_at}>{fmtTime(e.created_at)}</td>
              <td class="td whitespace-nowrap">
                <span class="mr-1.5 rounded px-1.5 py-px text-[10px] font-medium {SRC_STYLE[e.source] ?? ''}">
                  {SOURCES[e.source] ?? e.source}
                </span>
                <span class="font-medium text-ink">{e.actor}</span>
              </td>
              <td class="td whitespace-nowrap {danger(e.action) ? 'text-red-300' : ''}">
                {LABEL[e.action] ?? e.action}
                <span class="ml-1 font-mono text-[10px] text-ink-3">{e.action}</span>
              </td>
              <td class="td max-w-56 truncate font-mono text-xs" title={e.target}>
                {#if e.action.startsWith('message.') && e.target}<a class="link" href="#/m/{e.target}">
                    {e.target.slice(0, 8)}…
                  </a>{:else}{e.target || '–'}{/if}
              </td>
              <td class="td font-mono text-xs text-ink-3">{e.ip || '–'}</td>
              <td class="td text-right">
                {#if e.detail}<button
                    class="act text-xs"
                    aria-expanded={open === e.id}
                    onclick={() => (open = open === e.id ? null : e.id)}
                  >
                    {open === e.id ? 'Tutup' : 'Detail'}
                  </button>{/if}
              </td>
            </tr>
            {#if open === e.id}
              <tr>
                <td colspan="6" class="bg-surface-2 px-3 py-2">
                  <pre class="overflow-x-auto font-mono text-xs whitespace-pre-wrap text-ink-2">{JSON.stringify(
                      e.detail,
                      null,
                      2,
                    )}</pre>
                </td>
              </tr>
            {/if}
          {/each}
        </tbody>
      </table>
    </div>
  {:else}
    <div class="grid place-items-center gap-2 px-4 py-14 text-center" role={loaded ? undefined : 'status'}>
      <p class="text-sm font-medium text-ink">
        {!loaded ? 'Memuat audit log…' : q || action || source ? 'Tidak ada catatan yang cocok' : 'Belum ada catatan'}
      </p>
      {#if loaded}<p class="text-sm text-ink-3">
          {q || action || source
            ? 'Ubah kata kunci atau filter aksi dan sumber.'
            : 'Login, perubahan template, kontak, dan API key akan tercatat di sini.'}
        </p>{/if}
    </div>
  {/if}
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
