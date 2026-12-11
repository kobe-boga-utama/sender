<script>
  import { onMount } from 'svelte'
  import { api, fmtTime } from './api.js'
  import { relTime } from './format.js'
  import Icon from './Icon.svelte'

  let { session = '' } = $props() // #/groups?session=<nama>

  let sessions = $state([])
  let syncs = $state({}) // sesi -> { count, synced_at, error }
  let defSession = $state('')
  let sess = $state(session)
  let q = $state('')
  let data = $state(null) // { items, total, sync, auto_sync_minutes }
  let loading = $state(false)
  let error = $state('')
  let syncing = $state(false)
  let syncMsg = $state(null)
  let detail = $state({}) // id -> grup lengkap
  let copied = $state('')

  const cur = $derived(sess || defSession)
  const sessInfo = $derived(sessions.find((s) => s.name === cur))

  async function loadSessions() {
    try {
      const o = await api('/api/ui/waha')
      // sesi bawaan di depan, sisanya urut nama
      sessions = (o.sessions ?? []).toSorted((a, b) => (b.name === o.session) - (a.name === o.session) || a.name.localeCompare(b.name))
      syncs = o.groups ?? {}
      defSession = o.session
    } catch {}
  }

  onMount(async () => {
    await loadSessions()
    load()
  })

  const STATUS_DOT = { WORKING: 'bg-emerald-500', SCAN_QR_CODE: 'bg-amber-500', STARTING: 'bg-sky-500', FAILED: 'bg-red-500' }

  let seq = 0
  async function load() {
    const my = ++seq
    loading = true
    try {
      const p = new URLSearchParams()
      if (sess) p.set('session', sess)
      if (q.trim()) p.set('q', q.trim())
      const r = await api(`/api/v1/wa/groups?${p}`)
      if (my !== seq) return
      data = r
      error = ''
    } catch (e) {
      if (my === seq) error = e.message
    } finally {
      if (my === seq) loading = false
    }
  }

  // cari: tunda sedikit agar tidak request per ketukan
  let qTimer
  function onSearch() {
    clearTimeout(qTimer)
    qTimer = setTimeout(load, 250)
  }

  function pickSession(v) {
    if (v === defSession) v = ''
    if (v === sess) return
    q = ''
    sess = v
    detail = {}
    syncMsg = null
    history.replaceState(null, '', '#/groups' + (v ? `?session=${encodeURIComponent(v)}` : ''))
    load()
  }

  async function sync() {
    syncing = true
    syncMsg = null
    try {
      const r = await api(`/api/v1/wa/groups/sync?session=${encodeURIComponent(cur)}`, { method: 'POST' })
      syncMsg = { ok: true, msg: `${r.count} grup tersinkron dari WhatsApp` }
      detail = {}
    } catch (e) {
      syncMsg = { ok: false, msg: e.message }
    } finally {
      await Promise.all([load(), loadSessions()])
      syncing = false
    }
  }

  // ---- grup terpilih (panel kanan) + pilihan anggota untuk mention
  let selected = $state('') // id grup
  let picked = $state(new Set()) // nilai mention (nomor / JID lid) yang dicentang
  let mq = $state('') // cari anggota
  const group = $derived(detail[selected])
  const members = $derived(group?.participants ?? [])
  const mval = (p) => p.phone || p.id
  const shownMembers = $derived(
    members
      .filter((p) => !mq.trim() || mval(p).includes(mq.replace(/\D/g, '') || mq.trim()))
      .toSorted((a, b) => b.admin - a.admin || mval(a).localeCompare(mval(b))),
  )
  const allPicked = $derived(members.length > 0 && picked.size === members.length)

  async function select(id) {
    if (selected !== id) {
      selected = id
      picked = new Set()
      mq = ''
    }
    if (!detail[id] || detail[id].error) {
      // hasil yang datang setelah ganti sesi/sync (detail direset) dibuang: jangan isi panel dengan anggota sesi lain
      const at = cur
      const box = detail
      let res
      try {
        res = await api(`/api/v1/wa/groups/${encodeURIComponent(id)}?session=${encodeURIComponent(at)}`)
      } catch (e) {
        res = { error: e.message }
      }
      if (at === cur && box === detail) detail[id] = res
    }
  }
  // pilih grup pertama otomatis bila belum ada yang dipilih / pilihan hilang setelah sync atau ganti sesi
  $effect(() => {
    const items = data?.items ?? []
    if (items.length && !items.some((g) => g.id === selected)) select(items[0].id)
    else if (!items.length) selected = ''
  })

  function togglePick(v) {
    const n = new Set(picked)
    n.has(v) ? n.delete(v) : n.add(v)
    picked = n
  }
  const pickAll = () => (picked = new Set(members.map(mval)))
  const pickAdmins = () => (picked = new Set(members.filter((p) => p.admin).map(mval)))
  const pickNone = () => (picked = new Set())

  async function copy(text) {
    try {
      await navigator.clipboard.writeText(text)
      copied = text
      setTimeout(() => copied === text && (copied = ''), 1500)
    } catch {}
  }

  // buka form broadcast: grup terisi, mention = anggota terpilih ("all" bila semua dicentang)
  function sendHref(id, mention) {
    const p = new URLSearchParams({ group: id })
    if (sess && sess !== defSession) p.set('session', sess)
    if (mention) p.set('mention', mention)
    return `#/new?${p}`
  }
  const mentionParam = $derived(allPicked ? 'all' : [...picked].join(';'))
</script>

<div class="mb-4 flex items-end justify-between gap-4">
  <div class="min-w-0 flex-1">
    <h1 class="text-xl font-semibold tracking-tight">Grup WhatsApp</h1>
    <p class="mt-1 text-sm text-ink-2">
      Grup dikelompokkan per sesi (nomor WhatsApp): pilih sesi untuk melihat grupnya. Disimpan di database dan diperbarui
      otomatis{data?.auto_sync_minutes ? ` tiap ${data.auto_sync_minutes} menit` : ''}; klien API membaca dari cache ini, tidak langsung ke WAHA.
    </p>
  </div>
  <button onclick={sync} disabled={syncing || !cur} class="btn btn-primary shrink-0">
    <Icon name="refresh" size={15} />{syncing ? 'Menyinkronkan…' : `Sync ${cur || ''}`}
  </button>
</div>

<!-- sesi: grup selalu milik satu sesi (nomor WhatsApp) -->
<div class="mb-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-3" role="tablist" aria-label="Sesi WhatsApp">
  {#each sessions as s (s.name)}
    {@const g = syncs[s.name]}
    {@const on = s.name === cur}
    <button type="button" role="tab" aria-selected={on} onclick={() => pickSession(s.name)}
      class="card flex cursor-pointer flex-col gap-1.5 p-3.5 text-left transition {on ? 'border-brand ring-2 ring-brand/20' : 'hover:bg-surface-2/50'}">
      <span class="flex items-center gap-2">
        <span class="size-2 shrink-0 rounded-full {STATUS_DOT[s.status] ?? 'bg-slate-400'}" title={s.status}></span>
        <span class="truncate font-medium">{s.name}</span>
        {#if s.name === defSession}<span class="rounded-md bg-brand-soft px-1.5 py-0.5 text-[10px] font-medium text-brand">bawaan</span>{/if}
        <span class="ml-auto text-lg font-semibold tabular-nums">{g ? g.count : '—'}<span class="ml-1 text-xs font-normal text-ink-3">grup</span></span>
      </span>
      <span class="truncate text-xs text-ink-3">{s.me || s.status}</span>
      <span class="text-xs {g?.error ? 'text-red-600 dark:text-red-400' : 'text-ink-3'}">
        {#if g?.error}Sync gagal {relTime(g.attempted_at)}
        {:else if g?.synced_at}Sync {relTime(g.synced_at)}
        {:else}Belum pernah sync{/if}
      </span>
    </button>
  {/each}
</div>

<section class="card p-4">
  <div class="flex flex-wrap items-center gap-3">
    <span class="text-sm text-ink-2">Grup sesi <span class="font-mono font-medium text-ink">{cur || '—'}</span></span>
    <div class="relative min-w-56 flex-1">
      <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3"><Icon name="search" size={15} /></span>
      <input class="input pl-9" placeholder="Cari nama atau id grup" bind:value={q} oninput={onSearch} aria-label="Cari grup" />
    </div>
  </div>

  <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-ink-3">
    {#if data?.sync?.synced_at}
      <span title={fmtTime(data.sync.synced_at)}>Sync terakhir: {relTime(data.sync.synced_at)} · {data.sync.count} grup</span>
    {:else if data}
      <span>Belum pernah sync untuk sesi ini.</span>
    {/if}
    {#if sessInfo && sessInfo.status !== 'WORKING'}
      <span class="text-amber-700 dark:text-amber-300">Sesi berstatus {sessInfo.status}: sync otomatis menunggu sesi WORKING.</span>
    {/if}
  </div>
  {#if data?.sync?.error}
    <p class="mt-2 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-700 dark:text-red-300">
      Sync terakhir gagal ({relTime(data.sync.attempted_at)}): {data.sync.error}. Data di bawah dari sync berhasil sebelumnya.
    </p>
  {/if}
  {#if syncMsg}
    <p class="mt-2 text-xs {syncMsg.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-red-600 dark:text-red-400'}">{syncMsg.msg}</p>
  {/if}
</section>

{#if error}
  <p class="mt-4 text-sm text-red-600 dark:text-red-400">{error}</p>
{:else if data}
  <div class="mt-4 grid items-start gap-4 lg:grid-cols-12">
    <!-- daftar grup -->
    <section class="card overflow-hidden lg:col-span-5">
      <div class="flex items-center justify-between border-b border-line px-4 py-2.5 text-xs text-ink-3">
        <span>{data.total} grup{q ? ` cocok dengan “${q}”` : ''}</span>
        {#if loading}<span>Memuat…</span>{/if}
      </div>
      {#if data.items.length === 0}
        <div class="p-8 text-center text-sm text-ink-3">
          {#if q}Tidak ada grup yang cocok.
          {:else if data.sync?.synced_at}Nomor di sesi ini belum bergabung di grup mana pun.
          {:else}Cache masih kosong. Klik <b>Sync {cur}</b> untuk mengambil daftar grup sesi ini.{/if}
        </div>
      {:else}
        <ul class="max-h-[34rem] divide-y divide-line overflow-y-auto" role="listbox" aria-label="Daftar grup">
          {#each data.items as g (g.id)}
            {@const on = g.id === selected}
            <li>
              <button role="option" aria-selected={on} onclick={() => select(g.id)}
                class="flex w-full cursor-pointer items-center gap-3 px-4 py-2.5 text-left transition {on ? 'bg-brand-soft/60' : 'hover:bg-surface-2/60'}">
                <span class="grid size-9 shrink-0 place-items-center rounded-full text-sm font-semibold {on ? 'bg-brand text-brand-ink' : 'bg-surface-2 text-ink-2'}">{(g.name || '#').replace(/^[^\p{L}\p{N}]+/u, '').slice(0, 1).toUpperCase() || '#'}</span>
                <span class="min-w-0 flex-1">
                  <span class="block truncate text-sm font-medium">{g.name || '(tanpa nama)'}</span>
                  <span class="block truncate text-xs text-ink-3">{g.description || g.id}</span>
                </span>
                <span class="inline-flex shrink-0 items-center gap-1 text-xs text-ink-3 tabular-nums"><Icon name="user" size={11} />{g.size}</span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </section>

    <!-- detail grup + pilih anggota untuk mention -->
    <section class="card lg:sticky lg:top-20 lg:col-span-7">
      {#if !selected}
        <p class="p-8 text-center text-sm text-ink-3">Pilih grup untuk melihat anggotanya.</p>
      {:else if !group}
        <p class="p-8 text-center text-sm text-ink-3">Memuat anggota…</p>
      {:else if group.error}
        <p class="p-5 text-sm text-red-600 dark:text-red-400">{group.error}</p>
      {:else}
        <div class="border-b border-line p-4">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <h2 class="truncate text-base font-semibold">{group.name || '(tanpa nama)'}</h2>
              <button class="mt-0.5 inline-flex cursor-pointer items-center gap-1.5 font-mono text-xs text-ink-3 hover:text-ink" onclick={() => copy(group.id)} title="Salin id grup">
                {group.id}<Icon name={copied === group.id ? 'check' : 'copy'} size={11} />
              </button>
            </div>
            <a href={sendHref(group.id)} class="btn btn-secondary shrink-0 text-xs"><Icon name="send" size={13} />Kirim tanpa mention</a>
          </div>
          {#if group.description}<p class="mt-2 line-clamp-3 text-xs whitespace-pre-line text-ink-2">{group.description}</p>{/if}
          <p class="mt-2 text-xs text-ink-3">{members.length} anggota · {members.filter((p) => p.admin).length} admin</p>
        </div>

        <div class="p-4">
          <div class="mb-2 flex flex-wrap items-center gap-2">
            <h3 class="mr-auto text-sm font-medium">Mention anggota</h3>
            <button class="btn btn-ghost px-2 py-1 text-xs" onclick={pickAll} disabled={allPicked}>Semua</button>
            <button class="btn btn-ghost px-2 py-1 text-xs" onclick={pickAdmins} disabled={!members.some((p) => p.admin)}>Admin</button>
            <button class="btn btn-ghost px-2 py-1 text-xs" onclick={pickNone} disabled={!picked.size}>Kosongkan</button>
          </div>
          <div class="relative mb-2">
            <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3"><Icon name="search" size={14} /></span>
            <input class="input pl-8 text-xs" placeholder="Cari nomor anggota" bind:value={mq} aria-label="Cari anggota" />
          </div>
          <ul class="max-h-72 overflow-y-auto rounded-lg border border-line" aria-label="Anggota grup">
            {#each shownMembers as p (p.id)}
              {@const v = mval(p)}
              <li class="border-b border-line last:border-0">
                <label class="flex cursor-pointer items-center gap-2.5 px-3 py-1.5 text-sm hover:bg-surface-2/60">
                  <input type="checkbox" class="size-4 accent-[var(--color-brand)]" checked={picked.has(v)} onchange={() => togglePick(v)} />
                  <span class="font-mono text-[13px]">{p.phone ? '+' + p.phone : p.id}</span>
                  {#if p.admin}<span class="rounded bg-brand-soft px-1.5 text-[10px] font-medium text-brand">admin</span>{/if}
                  {#if !p.phone}<span class="text-[10px] text-ink-3" title="WhatsApp menyembunyikan nomor anggota ini (LID); mention tetap bisa">nomor tersembunyi</span>{/if}
                </label>
              </li>
            {:else}
              <li class="px-3 py-4 text-center text-xs text-ink-3">{members.length ? 'Tidak ada nomor yang cocok.' : 'Daftar anggota kosong.'}</li>
            {/each}
          </ul>

          <div class="mt-3 rounded-lg bg-surface-2/60 p-3">
            {#if picked.size}
              <p class="text-xs text-ink-3">Akan di-mention ({picked.size}):</p>
              <p class="mt-1 line-clamp-3 font-mono text-xs break-all text-emerald-700 dark:text-emerald-300">{[...picked].map((v) => '@' + v.replace(/@.*/, '')).join(' ')}</p>
            {:else}
              <p class="text-xs text-ink-3">Centang anggota yang ingin di-mention, bisa lebih dari satu. Token <span class="font-mono">@nomor</span> ditaruh di <span class="font-mono">{'{{mention}}'}</span> atau di akhir pesan.</p>
            {/if}
            <a href={picked.size ? sendHref(group.id, mentionParam) : undefined} aria-disabled={!picked.size}
              class="btn btn-primary mt-3 w-full {picked.size ? '' : 'pointer-events-none opacity-50'}">
              <Icon name="send" size={14} />{allPicked ? `Kirim + mention semua (${picked.size})` : `Kirim + mention ${picked.size || ''} orang`}
            </a>
          </div>
        </div>
      {/if}
    </section>
  </div>
{:else}
  <p class="mt-4 text-sm text-ink-3">Memuat…</p>
{/if}
