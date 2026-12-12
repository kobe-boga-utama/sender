<script>
  import { onMount, tick, untrack } from 'svelte'
  import { api, fmtTime } from './api.js'
  import { relTime } from './format.js'
  import Icon from './Icon.svelte'

  let { session = '' } = $props() // #/groups?session=<nama>

  let sessions = $state([])
  let syncs = $state({}) // sesi -> { count, synced_at, error }
  let defSession = $state('')
  let sess = $state(untrack(() => session)) // nilai awal saja; pilihan berikutnya disimpan ke URL lewat replaceState
  let q = $state('')
  let data = $state(null) // { items, total, sync, auto_sync_minutes }
  let loading = $state(false)
  let error = $state('')
  let syncing = $state(false)
  let syncMsg = $state(null)
  let detail = $state({}) // id -> grup lengkap
  let copied = $state('')

  const cur = $derived(sess || defSession)
  // komunitas (grup induk) dipisah dari grup biasa; grup di dalam komunitas tetap di daftar grup
  const communities = $derived((data?.items ?? []).filter((g) => g.community))
  const plainGroups = $derived((data?.items ?? []).filter((g) => !g.community))
  const byId = $derived(Object.fromEntries((data?.items ?? []).map((g) => [g.id, g])))
  const childrenOf = (id) => plainGroups.filter((g) => g.parent_id === id)
  const groupCount = (g) => (g ? g.count - (g.communities ?? 0) : null)
  const sessInfo = $derived(sessions.find((s) => s.name === cur))

  async function loadSessions() {
    try {
      const o = await api('/api/ui/waha')
      // sesi bawaan di depan, sisanya urut nama
      sessions = (o.sessions ?? []).toSorted(
        (a, b) => (b.name === o.session) - (a.name === o.session) || a.name.localeCompare(b.name),
      )
      syncs = o.groups ?? {}
      defSession = o.session
    } catch {}
  }

  onMount(async () => {
    await loadSessions()
    load()
  })

  const STATUS_DOT = {
    WORKING: 'bg-emerald-400',
    SCAN_QR_CODE: 'bg-amber-400',
    STARTING: 'bg-cyan-400',
    FAILED: 'bg-red-400',
  }
  let detailEl = $state()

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
    resetDetail()
    syncMsg = null
    history.replaceState(null, '', '#/groups' + (v ? `?session=${encodeURIComponent(v)}` : ''))
    load()
  }

  async function sync() {
    syncing = true
    syncMsg = null
    try {
      const r = await api(`/api/v1/wa/groups/sync?session=${encodeURIComponent(cur)}`, { method: 'POST' })
      const nc = r.sync?.communities ?? 0
      syncMsg = { ok: true, msg: `${r.count - nc} grup dan ${nc} komunitas tersinkron dari WhatsApp` }
      resetDetail()
    } catch (e) {
      syncMsg = { ok: false, msg: e.message }
    } finally {
      await Promise.all([load(), loadSessions()])
      syncing = false
    }
  }

  // grup terpilih (panel kanan) + pilihan anggota untuk mention
  let selected = $state('') // id grup
  let picked = $state(new Set()) // nilai mention (nomor / JID lid) yang dicentang
  let mq = $state('') // cari anggota
  const group = $derived(detail[selected])
  const selItem = $derived(byId[selected])
  const subGroups = $derived(selItem?.community ? childrenOf(selected) : [])
  const announcement = $derived(subGroups.find((g) => g.announcement))
  const members = $derived(group?.participants ?? [])
  const mval = (p) => p.phone || p.id
  const shownMembers = $derived(
    members
      .filter((p) => !mq.trim() || mval(p).includes(mq.replace(/\D/g, '') || mq.trim()))
      .toSorted((a, b) => b.admin - a.admin || mval(a).localeCompare(mval(b))),
  )
  const allPicked = $derived(members.length > 0 && picked.size === members.length)

  // detail direset saat sync / ganti sesi; gen naik supaya hasil fetch lama dibuang dan grup terpilih dimuat ulang
  let gen = 0
  const inflight = new Set() // `${gen}|${id}` yang sedang diambil
  function resetDetail() {
    gen++
    detail = {}
  }
  async function loadDetail(id) {
    const key = `${gen}|${id}`
    if (inflight.has(key)) return
    inflight.add(key)
    const g = gen
    const at = cur
    let res
    try {
      res = await api(`/api/v1/wa/groups/${encodeURIComponent(id)}?session=${encodeURIComponent(at)}`)
    } catch (e) {
      res = { error: e.message }
    } finally {
      inflight.delete(key)
    }
    // hasil yang datang setelah reset dibuang: jangan isi panel dengan anggota sesi lain / data sebelum sync
    if (g === gen && at === cur) detail[id] = res
  }

  function select(id) {
    if (selected !== id) {
      selected = id
      picked = new Set()
      mq = ''
    }
    if (detail[id]?.error) loadDetail(id) // klik ulang = coba lagi
    // ponsel/tablet: daftar dan detail bertumpuk, jadi bawa detail ke layar
    if (innerWidth < 1024)
      tick().then(() =>
        detailEl?.scrollIntoView({
          behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth',
          block: 'start',
        }),
      )
  }
  // anggota grup terpilih belum ada (baru dipilih, atau detail direset oleh sync) → ambil
  $effect(() => {
    const id = selected
    if (id && !detail[id]) untrack(() => loadDetail(id))
  })
  // pilih grup pertama otomatis bila belum ada yang dipilih / pilihan hilang setelah sync atau ganti sesi
  $effect(() => {
    const items = data?.items ?? []
    if (items.length && !items.some((g) => g.id === selected)) select((plainGroups[0] ?? items[0]).id)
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

<div class="mb-4 flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between sm:gap-4">
  <div class="min-w-0 flex-1">
    <h1 class="text-xl font-medium sm:text-2xl">Grup WhatsApp</h1>
    <p class="mt-1 max-w-2xl text-sm text-ink-3">
      Grup dikelompokkan per sesi (nomor WhatsApp): pilih sesi untuk melihat grupnya. Disimpan di database dan
      diperbarui otomatis{data?.auto_sync_minutes ? ` tiap ${data.auto_sync_minutes} menit` : ''}; klien API membaca
      dari cache ini, tidak langsung ke WAHA.
    </p>
  </div>
  <button onclick={sync} disabled={syncing || !cur} class="btn btn-secondary shrink-0 self-start max-sm:w-full">
    <Icon name="refresh" size={15} />{syncing ? 'Menyinkronkan…' : `Sync ${cur || ''}`}
  </button>
</div>

<!-- sesi: grup selalu milik satu sesi (nomor WhatsApp) -->
<div class="mb-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-3" role="tablist" aria-label="Sesi WhatsApp">
  {#each sessions as s (s.name)}
    {@const g = syncs[s.name]}
    {@const on = s.name === cur}
    <button
      type="button"
      role="tab"
      aria-selected={on}
      onclick={() => pickSession(s.name)}
      class="card flex flex-col gap-1.5 p-3.5 text-left transition {on
        ? 'border-ink-3 bg-surface-2'
        : 'hover:bg-surface-2'}"
    >
      <span class="flex items-center gap-2">
        <span
          class="size-2 shrink-0 rounded-full {STATUS_DOT[s.status] ?? 'bg-white/30'}"
          title={s.status}
          aria-hidden="true"
        ></span>
        <span class="truncate font-medium text-ink">{s.name}</span>
        {#if s.name === defSession}<span class="chip">bawaan</span>{/if}
        <span class="ml-auto text-lg font-medium text-ink tabular-nums">
          {g ? groupCount(g) : '–'}<span class="ml-1 text-xs font-normal text-ink-3">grup</span>
        </span>
      </span>
      <span class="flex gap-2 text-xs text-ink-3">
        <span class="truncate">{s.me || s.status}<span class="sr-only">, status {s.status}</span></span>{#if g}<span
            class="ml-auto shrink-0 tabular-nums"
          >
            {g.communities ?? 0} komunitas
          </span>{/if}
      </span>
      <span class="text-xs {g?.error ? 'text-red-300' : 'text-ink-3'}">
        {#if g?.error}Sync gagal {relTime(g.attempted_at)}
        {:else if g?.synced_at}Sync {relTime(g.synced_at)}
        {:else}Belum pernah sync{/if}
      </span>
    </button>
  {/each}
</div>

<section class="card p-4">
  <div class="flex flex-wrap items-center gap-3">
    <span class="text-sm text-ink-2">Grup sesi <span class="font-mono font-medium text-ink">{cur || '–'}</span></span>
    <div class="relative w-full min-w-0 sm:w-auto sm:min-w-56 sm:flex-1">
      <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3">
        <Icon name="search" size={15} />
      </span>
      <input
        class="input pl-9"
        placeholder="Cari nama atau id grup"
        bind:value={q}
        oninput={onSearch}
        aria-label="Cari grup"
      />
    </div>
  </div>

  <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-ink-3">
    {#if data?.sync?.synced_at}
      <span title={fmtTime(data.sync.synced_at)}>
        Sync terakhir: {relTime(data.sync.synced_at)} · {groupCount(data.sync)} grup · {data.sync.communities ?? 0} komunitas
      </span>
    {:else if data}
      <span>Belum pernah sync untuk sesi ini.</span>
    {/if}
    {#if sessInfo && sessInfo.status !== 'WORKING'}
      <span class="text-amber-300">Sesi berstatus {sessInfo.status}: sync otomatis menunggu sesi WORKING.</span>
    {/if}
  </div>
  {#if data?.sync?.error}
    <p class="mt-2 rounded-md border border-red-400/30 bg-red-400/10 px-3 py-2 text-xs text-red-300" role="alert">
      Sync terakhir gagal ({relTime(data.sync.attempted_at)}): {data.sync.error}. Data di bawah dari sync berhasil
      sebelumnya.
    </p>
  {/if}
  {#if syncMsg}
    <p class="mt-2 text-xs {syncMsg.ok ? 'text-emerald-300' : 'text-red-300'}" role="status">{syncMsg.msg}</p>
  {/if}
</section>

{#snippet item(g, extra)}
  {@const on = g.id === selected}
  <li>
    <button
      role="option"
      aria-selected={on}
      onclick={() => select(g.id)}
      class="flex min-h-12 w-full items-center gap-3 rounded-md px-2.5 py-2 text-left transition {on
        ? 'bg-surface-3'
        : 'hover:bg-surface-2'}"
    >
      <span
        class="grid size-9 shrink-0 place-items-center text-sm font-medium {g.community
          ? 'rounded-md'
          : 'rounded-full'} {on ? 'bg-ink text-canvas' : 'bg-surface-3 text-ink-2'}"
        aria-hidden="true"
      >
        {(g.name || '#')
          .replace(/^[^\p{L}\p{N}]+/u, '')
          .slice(0, 1)
          .toUpperCase() || '#'}
      </span>
      <span class="min-w-0 flex-1">
        <span class="flex items-center gap-1.5">
          <span class="truncate text-sm font-medium text-ink">{g.name || '(tanpa nama)'}</span>
          {#if g.announcement}<span
              class="shrink-0 rounded bg-amber-400/10 px-1.5 text-[10px] font-medium text-amber-300"
            >
              pengumuman
            </span>{/if}
        </span>
        <span class="block truncate text-xs text-ink-3">
          {#if g.parent_id}<span class="text-indigo-300">{g.parent_name || 'Komunitas'}</span>{' · '}{/if}{extra ||
            g.description ||
            g.id}
        </span>
      </span>
      <span class="inline-flex shrink-0 items-center gap-1 text-xs text-ink-3 tabular-nums">
        <Icon name="user" size={11} />{g.size}
      </span>
    </button>
  </li>
{/snippet}

{#if error}
  <p class="mt-4 text-sm text-red-300" role="alert">Grup gagal dimuat: {error}.</p>
{:else if data}
  <div class="mt-4 grid items-start gap-4 lg:grid-cols-12">
    <!-- daftar: komunitas dan grup di card terpisah -->
    <div class="grid min-w-0 gap-4 lg:col-span-5">
      {#if loading}<p class="-mb-2 text-right text-xs text-ink-3" role="status">Memuat grup…</p>{/if}
      {#if data.items.length === 0}
        <section class="card p-8 text-center text-sm text-ink-3">
          {#if q}Tidak ada grup atau komunitas yang cocok.
          {:else if data.sync?.synced_at}Nomor di sesi ini belum bergabung di grup mana pun.
          {:else}Cache masih kosong. Klik <b>Sync {cur}</b> untuk mengambil daftar grup sesi ini.{/if}
        </section>
      {:else}
        <section class="card overflow-hidden" aria-labelledby="h-comm">
          <div class="flex items-center gap-2 px-4 pt-3 pb-2">
            <h2 id="h-comm" class="text-sm font-medium">Komunitas</h2>
            <span class="ml-auto text-xs text-ink-3 tabular-nums">{communities.length}{q ? ' cocok' : ''}</span>
          </div>
          {#if communities.length === 0}
            <p class="px-4 pb-4 text-xs text-ink-3">
              {q ? 'Tidak ada komunitas yang cocok.' : 'Tidak ada komunitas di sesi ini.'}
            </p>
          {:else}
            <ul class="max-h-64 space-y-0.5 overflow-y-auto px-2 pb-2" role="listbox" aria-label="Daftar komunitas">
              {#each communities as g (g.id)}
                {@render item(g, `${childrenOf(g.id).length} grup`)}
              {/each}
            </ul>
          {/if}
        </section>

        <section class="card overflow-hidden" aria-labelledby="h-grp">
          <div class="flex items-center gap-2 px-4 pt-3 pb-2">
            <h2 id="h-grp" class="text-sm font-medium">Grup</h2>
            <span class="ml-auto text-xs text-ink-3 tabular-nums">
              {plainGroups.length}{q ? ` cocok dengan “${q}”` : ''}
            </span>
          </div>
          {#if plainGroups.length === 0}
            <p class="px-4 pb-4 text-xs text-ink-3">
              {q ? 'Tidak ada grup yang cocok.' : 'Tidak ada grup di sesi ini.'}
            </p>
          {:else}
            <ul class="max-h-[30rem] space-y-0.5 overflow-y-auto px-2 pb-2" role="listbox" aria-label="Daftar grup">
              {#each plainGroups as g (g.id)}
                {@render item(g)}
              {/each}
            </ul>
          {/if}
        </section>
      {/if}
    </div>

    <!-- detail grup + pilih anggota untuk mention -->
    <section bind:this={detailEl} class="card min-w-0 scroll-mt-16 lg:sticky lg:top-8 lg:col-span-7">
      {#if !selected}
        <p class="p-8 text-center text-sm text-ink-3">Pilih grup untuk melihat anggotanya.</p>
      {:else if !group}
        <p class="p-8 text-center text-sm text-ink-3" role="status">Memuat anggota…</p>
      {:else if group.error}
        <p class="p-5 text-sm text-red-300" role="alert">
          Anggota gagal dimuat: {group.error}. Ketuk grup sekali lagi untuk mencoba ulang.
        </p>
      {:else if group.community}
        <!-- komunitas: tidak bisa dikirimi pesan langsung; kirim lewat grup pengumuman / grup di dalamnya -->
        <div class="p-4">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0">
              <p class="text-xs text-indigo-300">Komunitas</p>
              <h2 class="truncate text-base font-medium">{group.name || '(tanpa nama)'}</h2>
              <button
                class="mt-0.5 inline-flex min-h-8 max-w-full items-center gap-1.5 font-mono text-xs break-all text-ink-3 hover:text-ink"
                onclick={() => copy(group.id)}
                title="Salin id komunitas"
                aria-label="Salin id komunitas {group.id}"
              >
                {group.id}<Icon name={copied === group.id ? 'check' : 'copy'} size={11} />
              </button>
            </div>
            {#if announcement}
              <a href={sendHref(announcement.id)} class="btn btn-primary shrink-0 text-xs">
                <Icon name="send" size={13} />Kirim pengumuman
              </a>
            {/if}
          </div>
          {#if group.description}<p class="mt-2 line-clamp-3 text-xs whitespace-pre-line text-ink-2">
              {group.description}
            </p>{/if}
          <p class="mt-3 rounded-md bg-surface-2 p-3 text-xs text-ink-2">
            WhatsApp tidak menerima pesan ke komunitas itu sendiri. Kirim ke <b>grup pengumuman</b> (semua anggota komunitas)
            atau ke salah satu grup di dalamnya.
          </p>
          <h3 class="mt-4 mb-2 text-sm font-medium">Grup di komunitas ini ({subGroups.length})</h3>
          {#if subGroups.length}
            <ul class="max-h-96 space-y-0.5 overflow-y-auto">
              {#each subGroups.toSorted((a, b) => b.announcement - a.announcement) as sg (sg.id)}
                <li>
                  <button
                    onclick={() => select(sg.id)}
                    class="flex min-h-11 w-full items-center gap-2.5 rounded-md px-2.5 py-2 text-left hover:bg-surface-2"
                  >
                    <span class="min-w-0 flex-1 truncate text-sm">{sg.name || sg.id}</span>
                    {#if sg.announcement}<span
                        class="shrink-0 rounded bg-amber-400/10 px-1.5 text-[10px] font-medium text-amber-300"
                      >
                        pengumuman
                      </span>{/if}
                    <span class="inline-flex shrink-0 items-center gap-1 text-xs text-ink-3 tabular-nums">
                      <Icon name="user" size={11} />{sg.size}
                    </span>
                  </button>
                </li>
              {/each}
            </ul>
          {:else}
            <p class="text-xs text-ink-3">
              {q
                ? 'Tidak ada grup komunitas ini yang cocok dengan pencarian.'
                : 'Nomor sesi ini belum bergabung di grup mana pun di komunitas ini.'}
            </p>
          {/if}
        </div>
      {:else}
        <div class="border-b border-line p-4">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0">
              <h2 class="truncate text-base font-medium">{group.name || '(tanpa nama)'}</h2>
              <button
                class="mt-0.5 inline-flex min-h-8 max-w-full items-center gap-1.5 font-mono text-xs break-all text-ink-3 hover:text-ink"
                onclick={() => copy(group.id)}
                title="Salin id grup"
                aria-label="Salin id grup {group.id}"
              >
                {group.id}<Icon name={copied === group.id ? 'check' : 'copy'} size={11} />
              </button>
            </div>
            <a href={sendHref(group.id)} class="btn btn-secondary shrink-0 text-xs">
              <Icon name="send" size={13} />Kirim tanpa mention
            </a>
          </div>
          {#if group.description}<p class="mt-2 line-clamp-3 text-xs whitespace-pre-line text-ink-2">
              {group.description}
            </p>{/if}
          <p class="mt-2 text-xs text-ink-3">
            {members.length} anggota · {members.filter((p) => p.admin).length} admin
            {#if selItem?.parent_id}· {selItem.announcement ? 'grup pengumuman' : 'bagian'} komunitas
              <button class="act" onclick={() => select(selItem.parent_id)}>
                {selItem.parent_name || selItem.parent_id}
              </button>{/if}
          </p>
        </div>

        <div class="p-4">
          <div class="mb-2 flex flex-wrap items-center gap-2">
            <h3 class="mr-auto text-sm font-medium">Mention anggota</h3>
            <button class="btn btn-ghost text-xs" onclick={pickAll} disabled={allPicked}>Semua</button>
            <button class="btn btn-ghost text-xs" onclick={pickAdmins} disabled={!members.some((p) => p.admin)}>
              Admin
            </button>
            <button class="btn btn-ghost text-xs" onclick={pickNone} disabled={!picked.size}>Kosongkan</button>
          </div>
          <div class="relative mb-2">
            <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3">
              <Icon name="search" size={14} />
            </span>
            <input class="input pl-8" placeholder="Cari nomor anggota" bind:value={mq} aria-label="Cari anggota" />
          </div>
          <ul class="max-h-72 overflow-y-auto rounded-md border border-line" aria-label="Anggota grup">
            {#each shownMembers as p (p.id)}
              {@const v = mval(p)}
              <li class="border-b border-line last:border-0">
                <label
                  class="flex min-h-10 items-center gap-2.5 px-3 py-1.5 text-sm hover:bg-surface-2 pointer-coarse:min-h-11"
                >
                  <input
                    type="checkbox"
                    class="size-4 accent-[var(--ink)]"
                    checked={picked.has(v)}
                    onchange={() => togglePick(v)}
                  />
                  <span class="font-mono text-[13px]">{p.phone ? '+' + p.phone : p.id}</span>
                  {#if p.admin}<span class="chip">admin</span>{/if}
                  {#if !p.phone}<span
                      class="text-[10px] text-ink-3"
                      title="WhatsApp menyembunyikan nomor anggota ini (LID); mention tetap bisa"
                    >
                      nomor tersembunyi
                    </span>{/if}
                </label>
              </li>
            {:else}
              <li class="px-3 py-4 text-center text-xs text-ink-3">
                {members.length ? 'Tidak ada nomor yang cocok.' : 'Daftar anggota kosong.'}
              </li>
            {/each}
          </ul>

          <div class="mt-3 rounded-md bg-surface-2 p-3">
            {#if picked.size}
              <p class="text-xs text-ink-3">Akan di-mention ({picked.size}):</p>
              <p class="mt-1 line-clamp-3 font-mono text-xs break-all text-ink">
                {[...picked].map((v) => '@' + v.replace(/@.*/, '')).join(' ')}
              </p>
            {:else}
              <p class="text-xs text-ink-3">
                Centang anggota yang ingin di-mention, bisa lebih dari satu. Token <span class="font-mono">@nomor</span>
                ditaruh di <span class="font-mono">{'{{mention}}'}</span> atau di akhir pesan.
              </p>
            {/if}
            <a
              href={picked.size ? sendHref(group.id, mentionParam) : undefined}
              aria-disabled={!picked.size}
              class="btn btn-primary mt-3 w-full {picked.size ? '' : 'pointer-events-none opacity-50'}"
            >
              <Icon name="send" size={14} />{allPicked
                ? `Kirim + mention semua (${picked.size})`
                : `Kirim + mention ${picked.size || ''} orang`}
            </a>
          </div>
        </div>
      {/if}
    </section>
  </div>
{:else}
  <p class="mt-4 text-sm text-ink-3" role="status">Memuat grup…</p>
{/if}
