<script>
  // Riwayat broadcast: 15 per halaman, filter status + rentang waktu. Filter & halaman disimpan di URL
  // (#/history?page=2&status=completed&range=7d) agar tetap sama saat kembali dari halaman detail.
  import { onMount } from 'svelte'
  import { api, fmtTime } from './api.js'
  import Badge from './Badge.svelte'
  import Summary from './Summary.svelte'
  import Icon from './Icon.svelte'
  import StatusFilter from './StatusFilter.svelte'
  import DateRangePicker, { RANGE_KEYS, resolveRange, parseYmd } from './DateRangePicker.svelte'

  const PAGE = 15
  const STATUSES = [
    ['processing', 'Diproses'],
    ['scheduled', 'Terjadwal'],
    ['completed', 'Selesai'],
    ['partial', 'Sebagian gagal'],
    ['cancelled', 'Dibatalkan'],
  ]

  // state dari URL
  const qs = new URLSearchParams(location.hash.split('?')[1] ?? '')
  let page = $state(Math.max(1, +qs.get('page') || 1))
  let statuses = $state((qs.get('status') ?? '').split(',').filter((s) => STATUSES.some(([k]) => k === s)))
  let range = $state(RANGE_KEYS.includes(qs.get('range')) ? qs.get('range') : 'all')
  let from = $state(qs.get('from') ?? '') // YYYY-MM-DD (rentang khusus)
  let to = $state(qs.get('to') ?? '')

  let items = $state([])
  let total = $state(0)
  let counts = $state({})
  let retention = $state(0)
  let error = $state('')
  let loaded = $state(false)
  let loading = $state(false)

  const pages = $derived(Math.max(1, Math.ceil(total / PAGE)))
  const allCount = $derived(Object.values(counts).reduce((a, b) => a + b, 0))
  const filtered = $derived(statuses.length > 0 || range !== 'all')

  // rentang yang dikirim ke server: [awal hari pertama, awal hari setelah hari terakhir) dalam waktu lokal.
  // Dihitung ulang setiap load agar preset relatif (Hari ini, 7 hari…) ikut bergeser lewat tengah malam.
  function bounds() {
    const [f, t] = resolveRange(range, from, to)
    return [f ? parseYmd(f) : null, t ? parseYmd(t, 1) : null]
  }
  const rangeInvalid = $derived(range === 'custom' && from && to && from > to)

  function syncUrl() {
    const p = new URLSearchParams()
    if (page > 1) p.set('page', page)
    if (statuses.length) p.set('status', statuses.join(','))
    if (range !== 'all') p.set('range', range)
    if (range === 'custom' && from) p.set('from', from)
    if (range === 'custom' && to) p.set('to', to)
    const s = p.toString()
    const h = '#/history' + (s ? '?' + s : '')
    history.replaceState(null, '', h)
    sessionStorage.setItem('historyHash', h) // tombol "kembali" di detail membuka halaman & filter yang sama
  }

  let seq = 0
  async function load() {
    if (rangeInvalid) return
    const my = ++seq
    const p = new URLSearchParams({ limit: PAGE, offset: (page - 1) * PAGE })
    if (statuses.length) p.set('status', statuses.join(','))
    const [f, t] = bounds()
    if (f) p.set('from', f.toISOString())
    if (t) p.set('to', t.toISOString())
    loading = true
    try {
      const r = await api(`/api/v1/messages?${p}`)
      if (my !== seq) return // respons lama (filter sudah berubah)
      items = r.items ?? []
      total = r.total
      counts = r.status_counts ?? {}
      retention = r.retention_days ?? 0
      error = ''
      // halaman melebihi jumlah halaman (mis. data terhapus): mundur ke halaman terakhir
      if (page > 1 && items.length === 0 && total > 0) {
        page = Math.ceil(total / PAGE)
        syncUrl()
        return load()
      }
    } catch (e) {
      if (my === seq) error = e.message
    } finally {
      if (my === seq) {
        loading = false
        loaded = true
      }
    }
  }

  // ubah filter → kembali ke halaman 1
  function apply(fn) {
    fn()
    page = 1
    syncUrl()
    load()
  }
  const toggleStatus = (k) =>
    apply(() => (statuses = statuses.includes(k) ? statuses.filter((s) => s !== k) : [...statuses, k]))
  const clearFilters = () => apply(() => ((statuses = []), (range = 'all'), (from = ''), (to = '')))

  function go(p) {
    page = Math.min(Math.max(1, p), pages)
    syncUrl()
    load()
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }

  // nomor halaman ringkas: 1 … 4 5 [6] 7 8 … 20
  const pageList = $derived.by(() => {
    const out = []
    for (let p = 1; p <= pages; p++) {
      if (p === 1 || p === pages || Math.abs(p - page) <= 2) out.push(p)
      else if (out.at(-1) !== '…') out.push('…')
    }
    return out
  })

  onMount(() => {
    syncUrl()
    load()
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  })
</script>

<!-- judul + filter dalam satu baris -->
<div class="mb-3 flex items-baseline justify-between gap-3">
  <h1 class="text-xl font-medium sm:text-2xl">
    Riwayat <span class="text-sm font-normal text-ink-3 tabular-nums">{total}</span>
  </h1>
  <span
    class="inline-flex items-center gap-1.5 text-xs text-ink-3"
    title={retention ? `Broadcast selesai disimpan ${retention} hari, lalu dihapus otomatis` : ''}
  >
    <span class="size-1.5 rounded-full bg-emerald-400" aria-hidden="true"></span>Diperbarui tiap 4 detik{#if retention}<span
        class="max-sm:hidden"
      >
        · disimpan {retention} hari
      </span>{/if}
  </span>
</div>
<div class="mb-4 flex flex-wrap items-center gap-2">
  <StatusFilter
    options={STATUSES}
    value={statuses}
    {counts}
    total={allCount}
    onchange={(v) => apply(() => (statuses = v))}
  />
  <DateRangePicker
    {range}
    {from}
    {to}
    maxDays={retention}
    onchange={(r, f, t) => apply(() => ((range = r), (from = f), (to = t)))}
  />
  {#if filtered}
    <button type="button" onclick={clearFilters} class="btn btn-ghost text-xs">
      <Icon name="x" size={13} />Hapus filter
    </button>
  {/if}
</div>
{#if rangeInvalid}<p class="mb-3 text-xs text-red-300">
    Tanggal awal harus sebelum atau sama dengan tanggal akhir.
  </p>{/if}

{#if error}<p class="mb-3 rounded-md bg-red-400/10 px-3 py-2 text-sm text-red-300" role="alert">
    Riwayat gagal dimuat: {error}. Dicoba lagi otomatis.
  </p>{/if}

<div class="card overflow-hidden transition-opacity {loading && loaded ? 'opacity-80' : ''}">
  {#if items.length}
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="bg-surface-2">
          <tr>
            <th class="th">Pesan</th><th class="th">Status</th><th class="th hidden md:table-cell">Progres</th><th
              class="th hidden md:table-cell"
            >
              Dibuat
            </th>
          </tr>
        </thead>
        <tbody class="divide-y divide-line">
          {#each items as m (m.id)}
            <tr class="transition hover:bg-surface-2">
              <td class="td max-w-0 md:max-w-sm">
                <a
                  href="#/m/{m.id}"
                  class="block truncate py-1 font-medium text-ink hover:underline"
                  title="{m.source === 'ui' ? 'UI' : 'API'} · {m.created_by || '–'} · {m.id}"
                >
                  {m.subject || m.body || m.wa_body || '(lampiran saja)'}
                </a>
                <div class="mt-1 space-y-1 md:hidden">
                  <span class="block text-xs text-ink-2">{fmtTime(m.created_at)}</span>
                  <Summary counts={m.counts} compact />
                </div>
              </td>
              <td class="td"><Badge status={m.status} /></td>
              <td class="td hidden md:table-cell"><Summary counts={m.counts} compact /></td>
              <td class="td hidden text-xs whitespace-nowrap text-ink-2 md:table-cell">{fmtTime(m.created_at)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else if filtered && loaded}
    <div class="grid place-items-center gap-2 px-4 py-12 text-center">
      <p class="text-sm font-medium text-ink">Tidak ada broadcast yang cocok dengan filter ini</p>
      <p class="text-sm text-ink-3">Coba status lain atau rentang tanggal yang lebih panjang.</p>
      <button type="button" onclick={clearFilters} class="btn btn-secondary mt-1">Hapus filter</button>
    </div>
  {:else}
    <div class="grid place-items-center gap-2 px-4 py-12 text-center" role={loaded ? undefined : 'status'}>
      <p class="text-sm font-medium text-ink">{loaded ? 'Belum ada broadcast' : 'Memuat riwayat…'}</p>
      {#if loaded}
        <p class="text-sm text-ink-3">
          Broadcast dari dashboard dan API akan tercatat di sini beserta status tiap penerima.
        </p>
        <a href="#/new" class="btn btn-primary mt-1"><Icon name="plus" size={15} />Buat broadcast pertama</a>
      {/if}
    </div>
  {/if}
</div>

{#if total > 0}
  <nav class="mt-4 flex items-center justify-between gap-3 text-sm text-ink-2" aria-label="Halaman">
    <span class="tabular-nums">
      <span class="max-sm:hidden">{(page - 1) * PAGE + 1}–{Math.min(page * PAGE, total)} dari {total}</span><span
        class="sm:hidden"
      >
        Hal. {page} dari {pages}
      </span>
    </span>
    {#if pages > 1}
      <div class="flex items-center gap-1">
        <button
          disabled={page === 1}
          onclick={() => go(page - 1)}
          class="btn btn-secondary px-2.5"
          aria-label="Halaman sebelumnya"
        >
          <Icon name="back" size={14} />
        </button>
        {#each pageList as p}
          {#if p === '…'}
            <span class="px-1.5 text-ink-3 max-sm:hidden">…</span>
          {:else}
            <button
              onclick={() => go(p)}
              aria-current={p === page ? 'page' : undefined}
              class="btn min-w-9 px-2.5 tabular-nums max-sm:hidden {p === page
                ? 'border border-ink-3 bg-surface-3 text-ink'
                : 'btn-secondary'}"
            >
              {p}
            </button>
          {/if}
        {/each}
        <button
          disabled={page === pages}
          onclick={() => go(page + 1)}
          class="btn btn-secondary px-2.5"
          aria-label="Halaman berikutnya"
        >
          <span class="inline-block rotate-180"><Icon name="back" size={14} /></span>
        </button>
      </div>
    {/if}
  </nav>
{/if}
