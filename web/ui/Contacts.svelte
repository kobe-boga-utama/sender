<script>
  // Buku kontak: daftar + filter tag, tambah/ubah, impor/ekspor CSV, aksi massal, dan daftar opt-out.
  import { onMount } from 'svelte'
  import { api, ApiError, fmtTime } from './api.js'
  import { confirmDialog, promptDialog } from './dialog.svelte.js'
  import Icon from './Icon.svelte'
  import SelectMenu from './SelectMenu.svelte'
  import Modal from './Modal.svelte'
  import OptOuts from './OptOuts.svelte'

  let { tab = 'contacts' } = $props()
  const PAGE = 50

  // daftar & filter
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

  // pilih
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
      if (
        !(await confirmDialog({
          title: `Hapus ${ids.length} kontak?`,
          message: 'Riwayat broadcast yang sudah terkirim tidak ikut terhapus.',
          confirmText: 'Hapus',
          danger: true,
        }))
      )
        return
    } else {
      const v = await promptDialog({
        title: action === 'tag' ? 'Tambah tag' : 'Lepas tag',
        label: 'Tag (pisahkan dengan koma)',
        validate: (x) => (x.trim() ? '' : 'Tag wajib diisi'),
      })
      if (!v) return
      body.tags = v
        .split(',')
        .map((x) => x.trim())
        .filter(Boolean)
    }
    try {
      await api('/api/v1/contacts/bulk', { method: 'POST', body })
      if (action === 'delete') selected = new Set()
      load()
    } catch (e) {
      error = e.message
    }
  }

  // tambah / ubah
  let editing = $state(null) // { id?, name, phone, email, tags, vars }
  let formErr = $state({})
  let formMsg = $state('')
  let saving = $state(false)

  function openEdit(c) {
    formErr = {}
    formMsg = ''
    editing = c
      ? {
          id: c.id,
          name: c.name,
          phone: c.phone,
          email: c.email,
          tags: c.tags.join(', '),
          vars: Object.entries(c.vars ?? {})
            .map(([k, v]) => `${k}=${v}`)
            .join('\n'),
        }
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
    const body = {
      name: editing.name,
      phone: editing.phone,
      email: editing.email,
      vars,
      tags: editing.tags
        .split(',')
        .map((x) => x.trim())
        .filter(Boolean),
    }
    try {
      await api(editing.id ? `/api/v1/contacts/${editing.id}` : '/api/v1/contacts', {
        method: editing.id ? 'PUT' : 'POST',
        body,
      })
      editing = null
      load()
    } catch (err) {
      formMsg = err.message
      if (err instanceof ApiError && Array.isArray(err.details))
        formErr = Object.fromEntries(err.details.map((d) => [d.field, d.error]))
    } finally {
      saving = false
    }
  }

  async function remove(c) {
    if (
      !(await confirmDialog({
        title: 'Hapus kontak?',
        message: `Kontak "${c.name || c.phone || c.email}" dihapus permanen.`,
        confirmText: 'Hapus',
        danger: true,
      }))
    )
      return
    try {
      await api(`/api/v1/contacts/${c.id}`, { method: 'DELETE' })
      load()
    } catch (e) {
      error = e.message
    }
  }

  // impor CSV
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
      const res = await fetch(`/api/v1/contacts/import?${p}`, {
        method: 'POST',
        headers: { 'Content-Type': 'text/csv' },
        body: importFile,
        credentials: 'same-origin',
      })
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
  const sendHref = $derived(
    `#/new?ctag=${encodeURIComponent(tags.join(','))}${tags.length > 1 ? `&cmatch=${match}` : ''}`,
  )
  const CSV_SAMPLE =
    'nama,nomor,email,tags,order\nNama Penerima,08xxxxxxxxxx,email@contoh.id,pelanggan|vip,INV-001\nNama Kedua,+628xxxxxxxxxx,,pelanggan,INV-002'
</script>

<div class="mb-4 flex flex-wrap items-end justify-between gap-3 sm:mb-6">
  <div>
    <h1 class="text-xl font-medium sm:text-2xl">Kontak</h1>
    <p class="mt-1 max-w-2xl text-sm text-ink-3">
      Penerima tersimpan yang dikelompokkan dengan tag. Kirim broadcast ke satu tag tanpa menyalin daftar nomor.
    </p>
  </div>
  <nav class="flex rounded-md border border-line bg-surface-2 p-0.5 text-sm font-medium" aria-label="Bagian kontak">
    {#each [['contacts', 'users', 'Kontak'], ['optouts', 'ban', 'Opt-out']] as [k, icon, l]}
      <a
        href={k === 'contacts' ? '#/contacts' : '#/contacts/optouts'}
        aria-current={tab === k ? 'page' : undefined}
        class="flex min-h-9 items-center gap-1.5 rounded px-3 transition pointer-coarse:min-h-11 {tab === k
          ? 'bg-surface-3 text-ink'
          : 'text-ink-3 hover:text-ink'}"
      >
        <Icon name={icon} size={14} />{l}
      </a>
    {/each}
  </nav>
</div>

{#if tab === 'optouts'}
  <OptOuts />
{:else}
  <div class="mb-3 flex flex-wrap items-center gap-2">
    <div class="relative w-full min-w-0 md:w-auto md:min-w-56 md:flex-1">
      <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3">
        <Icon name="search" size={15} />
      </span>
      <input
        class="input pl-9"
        placeholder="Cari nama, nomor, email…"
        bind:value={q}
        oninput={onSearch}
        aria-label="Cari kontak"
      />
    </div>
    <button class="btn btn-secondary" onclick={openImport}><Icon name="upload" size={14} />Impor CSV</button>
    <a class="btn btn-secondary" href={exportHref} download><Icon name="download" size={14} />Ekspor</a>
    <button class="btn btn-primary max-md:order-first max-md:w-full" onclick={() => openEdit(null)}>
      <Icon name="plus" size={15} />Tambah kontak
    </button>
  </div>

  {#if allTags.length}
    <div class="mb-3 flex flex-wrap items-center gap-1.5">
      <span class="mr-1 inline-flex items-center gap-1 text-xs text-ink-3"><Icon name="tag" size={12} />Tag</span>
      {#each allTags as t (t.tag)}
        {@const on = tags.includes(t.tag)}
        <button
          onclick={() => toggleTag(t.tag)}
          aria-pressed={on}
          class="min-h-8 rounded-full px-3 text-xs font-medium ring-1 ring-inset transition pointer-coarse:min-h-11 {on
            ? 'bg-ink text-canvas ring-ink'
            : 'bg-white/5 text-ink-2 ring-line-2 hover:bg-surface-2'}"
        >
          {t.tag} <span class="tabular-nums opacity-70">{t.count}</span>
        </button>
      {/each}
      {#if tags.length > 1}
        <div class="ml-1">
          <SelectMenu
            label="Mode tag"
            options={[
              { value: 'any', label: 'punya salah satu tag' },
              { value: 'all', label: 'punya semua tag' },
            ]}
            value={match}
            onchange={(v) => {
              match = v
              offset = 0
              load()
            }}
          />
        </div>
      {/if}
      {#if tags.length}
        <button
          class="act ml-1 min-h-8 text-xs"
          onclick={() => {
            tags = []
            offset = 0
            load()
          }}
        >
          Hapus filter
        </button>
        <a href={sendHref} class="btn btn-secondary text-xs max-sm:w-full sm:ml-auto">
          <Icon name="send" size={13} />Kirim broadcast ke tag ini
        </a>
      {/if}
    </div>
  {/if}

  {#if error}<p class="mb-3 rounded-md bg-red-400/10 px-3 py-2 text-sm text-red-300" role="alert">{error}</p>{/if}

  {#if selected.size}
    <div
      class="sticky top-14 z-10 mb-2 flex flex-wrap items-center gap-2 rounded-md border border-line-2 bg-surface-2 px-3 py-1.5 text-sm md:top-2"
    >
      <span class="font-medium text-ink tabular-nums">{selected.size} dipilih</span>
      <button class="btn btn-ghost text-xs" onclick={() => bulk('tag')}><Icon name="tag" size={13} />Tambah tag</button>
      <button class="btn btn-ghost text-xs" onclick={() => bulk('untag')}>Lepas tag</button>
      <a class="btn btn-ghost text-xs" href={`#/new?cids=${[...selected].join(',')}`}>
        <Icon name="send" size={13} />Kirim broadcast
      </a>
      <button class="btn btn-danger text-xs sm:ml-auto" onclick={() => bulk('delete')}>
        <Icon name="trash" size={13} />Hapus
      </button>
      <button class="btn btn-ghost text-xs" onclick={() => (selected = new Set())}>Batal pilih</button>
    </div>
  {/if}

  <div class="card overflow-hidden">
    {#if items.length}
      <!-- ponsel: satu blok per kontak -->
      <ul class="divide-y divide-line lg:hidden">
        <li class="flex items-center gap-3 bg-surface-2 px-4 py-1">
          <input id="all-m" type="checkbox" checked={allOnPage} onchange={toggleAll} />
          <label for="all-m" class="flex min-h-10 flex-1 items-center text-xs text-ink-3">
            Pilih semua di halaman ini
          </label>
        </li>
        {#each items as c (c.id)}
          <li class="flex gap-3 px-4 py-3 {selected.has(c.id) ? 'bg-surface-3' : ''}">
            <input
              type="checkbox"
              class="mt-1"
              checked={selected.has(c.id)}
              onchange={() => toggle(c.id)}
              aria-label="Pilih {c.name || c.phone || c.email}"
            />
            <div class="min-w-0 flex-1 text-sm">
              <p class="truncate font-medium text-ink">{c.name || c.phone || c.email}</p>
              {#if c.phone}<p class="mono truncate text-xs text-ink-2">
                  {c.phone}{#if c.opt_out?.wa}<span class="ml-1 font-sans text-amber-300">· opt-out</span>{/if}
                </p>{/if}
              {#if c.email}<p class="truncate text-xs text-ink-2">
                  {c.email}{#if c.opt_out?.email}<span
                      class="ml-1 {c.opt_out.email === 'bounce' ? 'text-red-300' : 'text-amber-300'}"
                    >
                      · {c.opt_out.email === 'bounce' ? 'bounce' : 'opt-out'}
                    </span>{/if}
                </p>{/if}
              {#if c.tags.length}<div class="mt-1.5 flex flex-wrap gap-1">
                  {#each c.tags as t}<span class="chip">{t}</span>{/each}
                </div>{/if}
            </div>
            <div class="flex shrink-0 flex-col">
              <button
                onclick={() => openEdit(c)}
                class="btn btn-ghost size-10 p-0"
                aria-label="Ubah {c.name || c.phone || c.email}"
              >
                <Icon name="pencil" size={15} />
              </button>
              <button
                onclick={() => remove(c)}
                class="btn btn-ghost size-10 p-0 text-red-300"
                aria-label="Hapus {c.name || c.phone || c.email}"
              >
                <Icon name="trash" size={15} />
              </button>
            </div>
          </li>
        {/each}
      </ul>

      <div class="hidden overflow-x-auto lg:block">
        <table class="w-full text-sm">
          <thead class="bg-surface-2">
            <tr>
              <th class="th w-8">
                <input
                  type="checkbox"
                  checked={allOnPage}
                  onchange={toggleAll}
                  aria-label="Pilih semua di halaman ini"
                />
              </th>
              <th class="th">Nama</th><th class="th">Nomor</th><th class="th">Email</th><th class="th">Tag</th><th
                class="th"
              >
                Variabel
              </th><th class="th text-right">Aksi</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-line">
            {#each items as c (c.id)}
              <tr class="transition hover:bg-surface-2 {selected.has(c.id) ? 'bg-surface-3' : ''}">
                <td class="td">
                  <input
                    type="checkbox"
                    checked={selected.has(c.id)}
                    onchange={() => toggle(c.id)}
                    aria-label="Pilih {c.name}"
                  />
                </td>
                <td class="td font-medium text-ink">{c.name || '–'}</td>
                <td class="td font-mono text-xs whitespace-nowrap">
                  {c.phone || '–'}
                  {#if c.opt_out?.wa}<span
                      class="ml-1 rounded bg-amber-400/10 px-1 font-sans text-[10px] font-medium text-amber-300"
                      title="Opt-out: {c.opt_out.wa}"
                    >
                      opt-out
                    </span>{/if}
                </td>
                <td class="td text-xs">
                  {c.email || '–'}
                  {#if c.opt_out?.email}<span
                      class="ml-1 rounded px-1 text-[10px] font-medium {c.opt_out.email === 'bounce'
                        ? 'bg-red-400/10 text-red-300'
                        : 'bg-amber-400/10 text-amber-300'}"
                      title="Opt-out: {c.opt_out.email}"
                    >
                      {c.opt_out.email === 'bounce' ? 'bounce' : 'opt-out'}
                    </span>{/if}
                </td>
                <td class="td">
                  <div class="flex flex-wrap gap-1">
                    {#each c.tags as t}<span class="chip">{t}</span>{/each}
                  </div>
                </td>
                <td
                  class="td max-w-48 truncate font-mono text-xs text-ink-3"
                  title={Object.entries(c.vars)
                    .map(([k, v]) => `${k}=${v}`)
                    .join('\n')}
                >
                  {Object.entries(c.vars)
                    .map(([k, v]) => `${k}=${v}`)
                    .join(' ') || '–'}
                </td>
                <td class="td text-right whitespace-nowrap">
                  <button
                    onclick={() => openEdit(c)}
                    class="btn btn-ghost size-8 p-0"
                    title="Ubah"
                    aria-label="Ubah {c.name}"
                  >
                    <Icon name="pencil" size={14} />
                  </button>
                  <button
                    onclick={() => remove(c)}
                    class="btn btn-ghost size-8 p-0 text-red-300"
                    title="Hapus"
                    aria-label="Hapus {c.name}"
                  >
                    <Icon name="trash" size={14} />
                  </button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <div class="grid place-items-center gap-2 px-4 py-14 text-center" role={loaded ? undefined : 'status'}>
        <p class="text-sm font-medium text-ink">
          {!loaded ? 'Memuat kontak…' : contactCount ? 'Tidak ada kontak yang cocok' : 'Belum ada kontak'}
        </p>
        {#if loaded && !contactCount}<p class="text-sm text-ink-3">
            Tambah satu per satu atau impor dari CSV (Excel: Simpan sebagai CSV UTF-8).
          </p>
        {:else if loaded}<p class="text-sm text-ink-3">Ubah kata kunci atau lepas filter tag.</p>{/if}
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
  {:else if loaded && items.length}
    <p class="mt-2 text-xs text-ink-3 tabular-nums">{total} kontak</p>
  {/if}
{/if}

<Modal open={!!editing} title={editing?.id ? 'Ubah kontak' : 'Tambah kontak'} onclose={() => (editing = null)}>
  {#if editing}
    <form onsubmit={save} class="space-y-3">
      <label class="block">
        <span class="label">Nama</span><input class="input" bind:value={editing.name} maxlength="120" />
      </label>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="block">
          <span class="label">Nomor WhatsApp</span><input
            class="input font-mono"
            inputmode="tel"
            bind:value={editing.phone}
            placeholder="08xx…"
          />
          {#if formErr.phone}<span class="mt-1 block text-xs text-red-300">{formErr.phone}</span>{/if}
        </label>
        <label class="block">
          <span class="label">Email</span><input class="input" type="email" bind:value={editing.email} />
          {#if formErr.email}<span class="mt-1 block text-xs text-red-300">{formErr.email}</span>{/if}
        </label>
      </div>
      <label class="block">
        <span class="label">Tag</span><input class="input" bind:value={editing.tags} placeholder="pelanggan, vip" />
        <span class="hint">Pisahkan dengan koma.</span>
        {#if formErr.tags}<span class="mt-1 block text-xs text-red-300">{formErr.tags}</span>{/if}
      </label>
      <label class="block">
        <span class="label">Variabel</span>
        <textarea
          class="input font-mono text-sm"
          rows="3"
          bind:value={editing.vars}
          placeholder={'kota=Bandung\norder=INV-001'}></textarea>
        <span class="hint">
          Satu per baris, <span class="font-mono">nama=nilai</span>; dipakai sebagai
          <span class="font-mono">{'{{nama}}'}</span> di isi pesan.
        </span>
        {#if formErr.vars}<span class="mt-1 block text-xs text-red-300">{formErr.vars}</span>{/if}
      </label>
      {#if formMsg && !Object.keys(formErr).length}<p class="text-sm text-red-300" role="alert">{formMsg}</p>{/if}
      <div class="flex justify-end gap-2 pt-1">
        <button type="button" class="btn btn-ghost" onclick={() => (editing = null)}>Batal</button>
        <button class="btn btn-primary" disabled={saving}>{saving ? 'Menyimpan…' : 'Simpan'}</button>
      </div>
    </form>
  {/if}
</Modal>

<Modal
  open={importing}
  title="Impor kontak dari CSV"
  subtitle="Kontak dengan nomor/email yang sama diperbarui"
  onclose={() => (importing = false)}
>
  <div class="space-y-3 text-sm">
    <p class="text-xs text-ink-2">
      Baris pertama = header. Kolom dikenali: <span class="font-mono">nama, nomor, email, tags</span> (tag dipisah
      <span class="font-mono">|</span>); kolom lain menjadi variabel. Pemisah koma atau titik koma.
    </p>
    <pre class="overflow-x-auto rounded-md bg-surface-2 p-2 font-mono text-[11px] text-ink-2">{CSV_SAMPLE}</pre>
    <input
      type="file"
      accept=".csv,text/csv"
      aria-label="File CSV"
      class="block w-full text-sm file:mr-3 file:min-h-10 file:rounded-md file:border file:border-line-2 file:bg-transparent file:px-3 file:text-sm file:text-ink-2 hover:file:bg-surface-2"
      onchange={(e) => {
        importFile = e.currentTarget.files?.[0] ?? null
        importRes = null
      }}
    />
    <label class="block">
      <span class="label">Tambahkan tag ke semua baris</span><input
        class="input"
        bind:value={importTags}
        placeholder="mis. promo-desember"
      />
    </label>
    {#if importErr}<p class="text-red-300" role="alert">{importErr}</p>{/if}
    {#if importRes}
      <div class="rounded-md border border-line p-3 text-xs" role="status">
        {#if importRes.dry_run}
          <p>
            <b class="tabular-nums">{importRes.valid}</b> baris valid{#if importRes.errors.length}, <b
                class="text-red-300 tabular-nums"
              >
                {importRes.errors.length}
              </b> bermasalah{/if}.
          </p>
        {:else}
          <p class="text-emerald-300">
            <b class="tabular-nums">{importRes.created}</b> kontak baru, <b class="tabular-nums">{importRes.updated}</b>
            diperbarui{#if importRes.errors.length}, <b class="text-red-300 tabular-nums">{importRes.errors.length}</b> dilewati{/if}.
          </p>
        {/if}
        {#if importRes.errors.length}
          <ul class="mt-2 max-h-36 list-disc space-y-0.5 overflow-auto pl-5 text-red-300">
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
        <button class="btn btn-secondary" disabled={!importFile || importBusy} onclick={() => runImport(true)}>
          Periksa
        </button>
        <button class="btn btn-primary" disabled={!importFile || importBusy} onclick={() => runImport(false)}>
          {importBusy ? 'Mengimpor…' : 'Impor'}
        </button>
      {/if}
    </div>
  </div>
</Modal>
