<script>
  // Buku kontak: daftar + filter tag, tambah/ubah, impor/ekspor CSV, aksi massal, dan daftar opt-out.
  import { onMount } from 'svelte'
  import { api, ApiError, fmtTime } from './api.js'
  import { confirmDialog, promptDialog } from './dialog.svelte.js'
  import Icon from './Icon.svelte'
  import Modal from './Modal.svelte'
  import OptOuts from './OptOuts.svelte'

  let { tab = 'contacts' } = $props()
  const PAGE = 50

  // ---- daftar & filter
  let items = $state([])
  let total = $state(0)
  let allTags = $state([])
  let contactCount = $state(0)
  let q = $state('')
  let tags = $state([])
  let match = $state('any')
  let offset = $state(0)
  let loaded = $state(false)
  let error = $state('')
  let selected = $state(new Set())

  const filterQS = () => {
    const p = new URLSearchParams()
    if (q.trim()) p.set('q', q.trim())
    if (tags.length) p.set('tag', tags.join(','))
    if (tags.length > 1) p.set('match', match)
    return p
  }

  let seq = 0
  async function load() {
    const my = ++seq
    const p = filterQS()
    p.set('limit', PAGE)
    p.set('offset', offset)
    try {
      const [r, t] = await Promise.all([api(`/api/v1/contacts?${p}`), api('/api/v1/contacts/tags')])
      if (my !== seq) return
      items = r.items ?? []
      total = r.total
      allTags = t.items ?? []
      contactCount = t.contacts ?? 0
      error = ''
    } catch (e) {
      error = e.message
    }
    loaded = true
  }
  onMount(load)

  let qTimer
  function onSearch() {
    clearTimeout(qTimer)
    qTimer = setTimeout(() => {
      offset = 0
      load()
    }, 250)
  }
  function toggleTag(t) {
    tags = tags.includes(t) ? tags.filter((x) => x !== t) : [...tags, t]
    offset = 0
    selected = new Set()
    load()
  }

  // ---- pilih
  const allOnPage = $derived(items.length > 0 && items.every((c) => selected.has(c.id)))
  function toggleAll() {
    const s = new Set(selected)
    if (allOnPage) items.forEach((c) => s.delete(c.id))
    else items.forEach((c) => s.add(c.id))
    selected = s
  }
  function toggle(id) {
    const s = new Set(selected)
    s.has(id) ? s.delete(id) : s.add(id)
    selected = s
  }

  async function bulk(action) {
    const ids = [...selected]
    let body = { ids, action }
    if (action === 'delete') {
      if (!(await confirmDialog({ title: `Hapus ${ids.length} kontak?`, message: 'Riwayat broadcast yang sudah terkirim tidak ikut terhapus.', confirmText: 'Hapus', danger: true }))) return
    } else {
      const v = await promptDialog({ title: action === 'tag' ? 'Tambah tag' : 'Lepas tag', label: 'Tag (pisahkan dengan koma)', validate: (x) => (x.trim() ? '' : 'Tag wajib diisi') })
      if (!v) return
      body.tags = v.split(',').map((x) => x.trim()).filter(Boolean)
    }
    try {
      await api('/api/v1/contacts/bulk', { method: 'POST', body })
      if (action === 'delete') selected = new Set()
      load()
    } catch (e) {
      error = e.message
    }
  }

  // ---- tambah / ubah
  let editing = $state(null) // { id?, name, phone, email, tags, vars }
  let formErr = $state({})
  let formMsg = $state('')
  let saving = $state(false)

  function openEdit(c) {
    formErr = {}
    formMsg = ''
    editing = c
      ? { id: c.id, name: c.name, phone: c.phone, email: c.email, tags: c.tags.join(', '), vars: Object.entries(c.vars ?? {}).map(([k, v]) => `${k}=${v}`).join('\n') }
      : { name: '', phone: '', email: '', tags: tags.join(', '), vars: '' }
  }

  async function save(e) {
    e.preventDefault()
    saving = true
    formErr = {}
    formMsg = ''
    const vars = {}
    for (const line of editing.vars.split('\n')) {
      const i = line.indexOf('=')
      if (i > 0) vars[line.slice(0, i).trim()] = line.slice(i + 1).trim()
    }
    const body = { name: editing.name, phone: editing.phone, email: editing.email, vars, tags: editing.tags.split(',').map((x) => x.trim()).filter(Boolean) }
    try {
      await api(editing.id ? `/api/v1/contacts/${editing.id}` : '/api/v1/contacts', { method: editing.id ? 'PUT' : 'POST', body })
      editing = null
      load()
    } catch (err) {
      formMsg = err.message
      if (err instanceof ApiError && Array.isArray(err.details)) formErr = Object.fromEntries(err.details.map((d) => [d.field, d.error]))
    } finally {
      saving = false
    }
  }

  async function remove(c) {
    if (!(await confirmDialog({ title: 'Hapus kontak?', message: `Kontak "${c.name || c.phone || c.email}" dihapus permanen.`, confirmText: 'Hapus', danger: true }))) return
    try {
      await api(`/api/v1/contacts/${c.id}`, { method: 'DELETE' })
      load()
    } catch (e) {
      error = e.message
    }
  }

  // ---- impor CSV
  let importing = $state(false)
  let importFile = $state(null)
  let importTags = $state('')
  let importRes = $state(null)
  let importErr = $state('')
  let importBusy = $state(false)

  async function runImport(dry) {
    importBusy = true
    importErr = ''
    try {
      const p = new URLSearchParams()
      if (importTags.trim()) p.set('tags', importTags)
      if (dry) p.set('dry_run', 'true')
      const res = await fetch(`/api/v1/contacts/import?${p}`, { method: 'POST', headers: { 'Content-Type': 'text/csv' }, body: importFile, credentials: 'same-origin' })
      const data = await res.json().catch(() => null)
      if (!res.ok) throw new ApiError(res.status, data)
      importRes = data
      if (!dry) load()
    } catch (e) {
      importErr = e.message
    } finally {
      importBusy = false
    }
  }
  function openImport() {
    importing = true
    importFile = null
    importRes = null
    importErr = ''
    importTags = tags.join(', ')
  }

  const exportHref = $derived(`/api/v1/contacts/export?${filterQS()}`)
  const sendHref = $derived(`#/new?ctag=${encodeURIComponent(tags.join(','))}${tags.length > 1 ? `&cmatch=${match}` : ''}`)
  const CSV_SAMPLE = 'nama,nomor,email,tags,order\nBudi Santoso,081234567890,budi@contoh.id,pelanggan|vip,INV-001\nSari Dewi,+628111222333,,pelanggan,INV-002'
</script>

<div class="mb-3 flex flex-wrap items-end justify-between gap-3">
  <div>
    <h1 class="text-xl font-semibold tracking-tight">Kontak</h1>
    <p class="mt-1 text-sm text-ink-2">Penerima tersimpan yang dikelompokkan dengan tag. Kirim broadcast ke satu tag tanpa menyalin daftar nomor.</p>
  </div>
  <div class="flex rounded-lg border border-line bg-surface-2/60 p-0.5 text-sm font-medium" role="tablist">
    {#each [['contacts', 'users', 'Kontak'], ['optouts', 'ban', 'Opt-out']] as [k, icon, l]}
      <a href={k === 'contacts' ? '#/contacts' : '#/contacts/optouts'} role="tab" aria-selected={tab === k}
        class="flex items-center gap-1.5 rounded-md px-3 py-1.5 transition {tab === k ? 'bg-surface text-ink shadow-sm' : 'text-ink-3 hover:text-ink'}"><Icon name={icon} size={14} />{l}</a>
    {/each}
  </div>
</div>

{#if tab === 'optouts'}
  <OptOuts />
{:else}
  <div class="mb-3 flex flex-wrap items-center gap-2">
    <div class="relative min-w-56 flex-1">
      <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3"><Icon name="search" size={15} /></span>
      <input class="input pl-9" placeholder="Cari nama, nomor, email…" bind:value={q} oninput={onSearch} aria-label="Cari kontak" />
    </div>
    <button class="btn btn-secondary" onclick={openImport}><Icon name="upload" size={14} />Impor CSV</button>
    <a class="btn btn-secondary" href={exportHref} download><Icon name="download" size={14} />Ekspor</a>
    <button class="btn btn-primary" onclick={() => openEdit(null)}><Icon name="plus" size={15} />Tambah kontak</button>
  </div>

  {#if allTags.length}
    <div class="mb-3 flex flex-wrap items-center gap-1.5">
      <span class="mr-1 inline-flex items-center gap-1 text-xs text-ink-3"><Icon name="tag" size={12} />Tag</span>
      {#each allTags as t (t.tag)}
        {@const on = tags.includes(t.tag)}
        <button onclick={() => toggleTag(t.tag)}
          class="cursor-pointer rounded-full px-2.5 py-0.5 text-xs font-medium ring-1 ring-inset transition {on ? 'bg-brand text-brand-ink ring-brand' : 'bg-surface text-ink-2 ring-line hover:bg-surface-2'}">
          {t.tag} <span class="tabular-nums opacity-70">{t.count}</span>
        </button>
      {/each}
      {#if tags.length > 1}
        <select class="input ml-1 w-auto py-0.5 text-xs" bind:value={match} onchange={() => { offset = 0; load() }} aria-label="Mode tag">
          <option value="any">punya salah satu tag</option>
          <option value="all">punya semua tag</option>
        </select>
      {/if}
      {#if tags.length}
        <button class="ml-1 cursor-pointer text-xs text-ink-3 hover:text-ink" onclick={() => { tags = []; offset = 0; load() }}>Hapus filter</button>
        <a href={sendHref} class="btn btn-secondary ml-auto py-1 text-xs"><Icon name="send" size={13} />Kirim broadcast ke tag ini</a>
      {/if}
    </div>
  {/if}

  {#if error}<p class="mb-3 rounded-lg bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400">{error}</p>{/if}

  {#if selected.size}
    <div class="mb-2 flex flex-wrap items-center gap-2 rounded-lg border border-brand/30 bg-brand-soft/50 px-3 py-1.5 text-sm">
      <span class="font-medium tabular-nums">{selected.size} dipilih</span>
      <button class="btn btn-ghost py-1 text-xs" onclick={() => bulk('tag')}><Icon name="tag" size={13} />Tambah tag</button>
      <button class="btn btn-ghost py-1 text-xs" onclick={() => bulk('untag')}>Lepas tag</button>
      <a class="btn btn-ghost py-1 text-xs" href={`#/new?cids=${[...selected].join(',')}`}><Icon name="send" size={13} />Kirim broadcast</a>
      <button class="btn btn-danger ml-auto py-1 text-xs" onclick={() => bulk('delete')}><Icon name="trash" size={13} />Hapus</button>
      <button class="btn btn-ghost py-1 text-xs" onclick={() => (selected = new Set())}>Batal</button>
    </div>
  {/if}

  <div class="card overflow-hidden">
    {#if items.length}
      <div class="overflow-x-auto">
        <table class="w-full text-sm">
          <thead class="bg-surface-2/60">
            <tr>
              <th class="th w-8"><input type="checkbox" checked={allOnPage} onchange={toggleAll} aria-label="Pilih semua di halaman ini" /></th>
              <th class="th">Nama</th><th class="th">Nomor</th><th class="th">Email</th><th class="th">Tag</th><th class="th">Variabel</th><th class="th text-right">Aksi</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-line">
            {#each items as c (c.id)}
              <tr class="transition hover:bg-surface-2/50 {selected.has(c.id) ? 'bg-brand-soft/40' : ''}">
                <td class="td"><input type="checkbox" checked={selected.has(c.id)} onchange={() => toggle(c.id)} aria-label="Pilih {c.name}" /></td>
                <td class="td font-medium">{c.name || '—'}</td>
                <td class="td font-mono text-xs whitespace-nowrap">
                  {c.phone || '—'}
                  {#if c.opt_out?.wa}<span class="ml-1 rounded bg-amber-500/10 px-1 font-sans text-[10px] font-medium text-amber-700 dark:text-amber-300" title="Opt-out: {c.opt_out.wa}">opt-out</span>{/if}
                </td>
                <td class="td text-xs">
                  {c.email || '—'}
                  {#if c.opt_out?.email}<span class="ml-1 rounded px-1 text-[10px] font-medium {c.opt_out.email === 'bounce' ? 'bg-red-500/10 text-red-700 dark:text-red-300' : 'bg-amber-500/10 text-amber-700 dark:text-amber-300'}" title="Opt-out: {c.opt_out.email}">{c.opt_out.email === 'bounce' ? 'bounce' : 'opt-out'}</span>{/if}
                </td>
                <td class="td">
                  <div class="flex flex-wrap gap-1">
                    {#each c.tags as t}<span class="rounded-full bg-surface-2 px-2 py-px text-[11px] text-ink-2">{t}</span>{/each}
                  </div>
                </td>
                <td class="td max-w-48 truncate font-mono text-xs text-ink-3" title={Object.entries(c.vars).map(([k, v]) => `${k}=${v}`).join('\n')}>
                  {Object.entries(c.vars).map(([k, v]) => `${k}=${v}`).join(' ') || '—'}
                </td>
                <td class="td text-right whitespace-nowrap">
                  <button onclick={() => openEdit(c)} class="btn btn-ghost px-1.5 py-1" title="Ubah" aria-label="Ubah {c.name}"><Icon name="pencil" size={14} /></button>
                  <button onclick={() => remove(c)} class="btn btn-ghost px-1.5 py-1 text-red-600 dark:text-red-400" title="Hapus" aria-label="Hapus {c.name}"><Icon name="trash" size={14} /></button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <div class="grid place-items-center gap-2 px-4 py-14 text-center">
        <span class="grid size-11 place-items-center rounded-full bg-surface-2 text-ink-3"><Icon name="users" size={20} /></span>
        <p class="text-sm font-medium">{!loaded ? 'Memuat…' : contactCount ? 'Tidak ada kontak yang cocok' : 'Belum ada kontak'}</p>
        {#if loaded && !contactCount}<p class="text-xs text-ink-3">Tambah satu per satu atau impor dari CSV (Excel: Simpan sebagai CSV UTF-8).</p>{/if}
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
  {:else if loaded && items.length}
    <p class="mt-2 text-xs text-ink-3 tabular-nums">{total} kontak</p>
  {/if}
{/if}

<Modal open={!!editing} title={editing?.id ? 'Ubah kontak' : 'Tambah kontak'} onclose={() => (editing = null)}>
  {#if editing}
    <form onsubmit={save} class="space-y-3">
      <label class="block"><span class="label">Nama</span><input class="input" bind:value={editing.name} maxlength="120" /></label>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="block"><span class="label">Nomor WhatsApp</span><input class="input font-mono" bind:value={editing.phone} placeholder="0812…" />
          {#if formErr.phone}<span class="mt-1 block text-xs text-red-600 dark:text-red-400">{formErr.phone}</span>{/if}</label>
        <label class="block"><span class="label">Email</span><input class="input" type="email" bind:value={editing.email} />
          {#if formErr.email}<span class="mt-1 block text-xs text-red-600 dark:text-red-400">{formErr.email}</span>{/if}</label>
      </div>
      <label class="block"><span class="label">Tag</span><input class="input" bind:value={editing.tags} placeholder="pelanggan, vip" />
        <span class="hint">Pisahkan dengan koma.</span>
        {#if formErr.tags}<span class="mt-1 block text-xs text-red-600 dark:text-red-400">{formErr.tags}</span>{/if}</label>
      <label class="block"><span class="label">Variabel</span>
        <textarea class="input font-mono text-xs" rows="3" bind:value={editing.vars} placeholder={'kota=Bandung\norder=INV-001'}></textarea>
        <span class="hint">Satu per baris, <span class="font-mono">nama=nilai</span>; dipakai sebagai <span class="font-mono">{'{{nama}}'}</span> di isi pesan.</span>
        {#if formErr.vars}<span class="mt-1 block text-xs text-red-600 dark:text-red-400">{formErr.vars}</span>{/if}</label>
      {#if formMsg && !Object.keys(formErr).length}<p class="text-sm text-red-600 dark:text-red-400">{formMsg}</p>{/if}
      <div class="flex justify-end gap-2 pt-1">
        <button type="button" class="btn btn-ghost" onclick={() => (editing = null)}>Batal</button>
        <button class="btn btn-primary" disabled={saving}>{saving ? 'Menyimpan…' : 'Simpan'}</button>
      </div>
    </form>
  {/if}
</Modal>

<Modal open={importing} title="Impor kontak dari CSV" subtitle="Kontak dengan nomor/email yang sama diperbarui" onclose={() => (importing = false)}>
  <div class="space-y-3 text-sm">
    <p class="text-xs text-ink-2">
      Baris pertama = header. Kolom dikenali: <span class="font-mono">nama, nomor, email, tags</span> (tag dipisah <span class="font-mono">|</span>);
      kolom lain menjadi variabel. Pemisah koma atau titik koma.
    </p>
    <pre class="overflow-x-auto rounded-lg bg-surface-2 p-2 font-mono text-[11px] text-ink-2">{CSV_SAMPLE}</pre>
    <input type="file" accept=".csv,text/csv" class="block w-full text-sm" onchange={(e) => { importFile = e.currentTarget.files?.[0] ?? null; importRes = null }} />
    <label class="block"><span class="label">Tambahkan tag ke semua baris</span><input class="input" bind:value={importTags} placeholder="mis. promo-desember" /></label>
    {#if importErr}<p class="text-red-600 dark:text-red-400">{importErr}</p>{/if}
    {#if importRes}
      <div class="rounded-lg border border-line p-3 text-xs">
        {#if importRes.dry_run}
          <p><b class="tabular-nums">{importRes.valid}</b> baris valid{#if importRes.errors.length}, <b class="text-red-600 tabular-nums dark:text-red-400">{importRes.errors.length}</b> bermasalah{/if}.</p>
        {:else}
          <p class="text-emerald-700 dark:text-emerald-300"><b class="tabular-nums">{importRes.created}</b> kontak baru, <b class="tabular-nums">{importRes.updated}</b> diperbarui{#if importRes.errors.length}, <b class="text-red-600 tabular-nums dark:text-red-400">{importRes.errors.length}</b> dilewati{/if}.</p>
        {/if}
        {#if importRes.errors.length}
          <ul class="mt-2 max-h-36 list-disc space-y-0.5 overflow-auto pl-5 text-red-700 dark:text-red-300">
            {#each importRes.errors.slice(0, 50) as e}<li>Baris {e.line}: {e.error}</li>{/each}
            {#if importRes.errors.length > 50}<li>… dan {importRes.errors.length - 50} lainnya</li>{/if}
          </ul>
        {/if}
      </div>
    {/if}
    <div class="flex justify-end gap-2 pt-1">
      {#if importRes && !importRes.dry_run}
        <button class="btn btn-primary" onclick={() => (importing = false)}>Selesai</button>
      {:else}
        <button class="btn btn-secondary" disabled={!importFile || importBusy} onclick={() => runImport(true)}>Periksa</button>
        <button class="btn btn-primary" disabled={!importFile || importBusy} onclick={() => runImport(false)}>{importBusy ? 'Mengimpor…' : 'Impor'}</button>
      {/if}
    </div>
  </div>
</Modal>
