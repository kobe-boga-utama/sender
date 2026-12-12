<script>
  import { confirmDialog } from './dialog.svelte.js'
  import { onMount, untrack } from 'svelte'
  import { api, ApiError } from './api.js'
  import { varsOf, relTime } from './format.js'
  import { STARTERS } from './starters.js'
  import Icon from './Icon.svelte'
  import BodyEditor from './BodyEditor.svelte'
  import MessagePreview from './MessagePreview.svelte'

  let { id = 'new', starter = '' } = $props()
  const isNew = untrack(() => id === 'new') // App me-mount ulang editor ({#key}) bila id berubah

  const blank = { name: '', description: '', subject: '', body: '', format: 'text', wa_body: '' }
  const snap = (f) => JSON.stringify([f.name, f.description, f.subject, f.body, f.format, f.wa_body])

  let form = $state({ ...blank })
  let meta = $state(null) // id, created_by, updated_at
  let original = $state(snap(blank))
  let waCustom = $state(false)
  let loaded = $state(isNew)
  let loadError = $state('')

  onMount(async () => {
    if (isNew) {
      const s = STARTERS.find((x) => x.key === starter)
      if (s) form = { ...blank, ...s.tpl }
      waCustom = !!form.wa_body
      return
    }
    try {
      const t = await api(`/api/v1/templates/${encodeURIComponent(id)}`)
      setFrom(t)
    } catch (e) {
      loadError = e.status === 404 ? 'Template tidak ditemukan atau sudah dihapus.' : e.message
    }
    loaded = true
  })

  function setFrom(t) {
    form = {
      name: t.name,
      description: t.description,
      subject: t.subject,
      body: t.body,
      format: t.format,
      wa_body: t.wa_body,
    }
    meta = { id: t.id, created_by: t.created_by, updated_at: t.updated_at }
    original = snap(form)
    waCustom = !!t.wa_body
  }

  const payload = $derived({ ...form, wa_body: waCustom ? form.wa_body : '' })
  const dirty = $derived(snap(payload) !== original)

  // simpan / hapus
  let busy = $state(false)
  let error = $state('')
  let fieldErr = $state({})
  let justSaved = $state(false)

  async function save() {
    if (busy) return
    busy = true
    error = ''
    fieldErr = {}
    try {
      const t = meta
        ? await api(`/api/v1/templates/${meta.id}`, { method: 'PUT', body: payload })
        : await api('/api/v1/templates', { method: 'POST', body: payload })
      setFrom(t)
      justSaved = true
      setTimeout(() => (justSaved = false), 2000)
      if (isNew) history.replaceState(null, '', `#/templates/${t.id}`)
    } catch (err) {
      error = err.message
      if (err instanceof ApiError && Array.isArray(err.details)) {
        fieldErr = Object.fromEntries(err.details.map((d) => [d.field, d.error]))
        if ((fieldErr.subject || fieldErr.body || fieldErr.format) && tab !== 'email') tab = 'email'
      } else if (err.status === 409) fieldErr = { name: err.message }
    } finally {
      busy = false
    }
  }

  async function remove() {
    if (
      !(await confirmDialog({
        title: 'Hapus template?',
        message: `Template "${form.name}" dihapus. Broadcast yang sudah dibuat tidak terpengaruh.`,
        confirmText: 'Hapus',
        danger: true,
      }))
    )
      return
    try {
      await api(`/api/v1/templates/${meta.id}`, { method: 'DELETE' })
      original = snap(payload) // lewati peringatan perubahan
      location.hash = '#/templates'
    } catch (err) {
      error = err.message
    }
  }

  async function leave(e) {
    if (!dirty) return
    e.preventDefault()
    const href = e.currentTarget.getAttribute('href')
    if (
      await confirmDialog({
        title: 'Tinggalkan halaman?',
        message: 'Perubahan belum disimpan.',
        confirmText: 'Tinggalkan',
        danger: true,
      })
    ) {
      original = snap(payload) // lewati peringatan
      location.hash = href
    }
  }

  function onKey(e) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
      e.preventDefault()
      save()
    }
  }

  // editor
  let tab = $state('email') // email | wa
  const vars = $derived(varsOf(form.subject, form.body, waCustom ? form.wa_body : ''))
  const chips = $derived([...new Set(['nama', ...vars])])

  // data contoh & pratinjau (dirender server, sama dengan pengiriman)
  let sample = $state({ nama: 'Nama Penerima' })
  let view = $state('wa') // wa | email
  $effect(() => {
    view = tab
  })

  let preview = $state(null)
  let previewing = $state(false)
  $effect(() => {
    const recipient = {
      name: sample.nama ?? '',
      vars: Object.fromEntries(
        vars.filter((v) => v !== 'nama' && v !== 'name').map((v) => [v, sample[v]?.trim() || `[${v}]`]),
      ),
    }
    const req = { ...payload, recipient }
    if (!loaded) return
    previewing = true
    const t = setTimeout(async () => {
      try {
        preview = await api('/api/v1/preview', { method: 'POST', body: req })
      } catch {}
      previewing = false
    }, 250)
    return () => clearTimeout(t)
  })
</script>

<svelte:window onkeydown={onKey} onbeforeunload={(e) => dirty && e.preventDefault()} />

{#if loadError}
  <a href="#/templates" class="link -ml-1 inline-flex min-h-10 items-center gap-1.5 px-1 text-sm">
    <Icon name="back" size={14} />Template
  </a>
  <div class="card mt-4 grid place-items-center gap-2 px-4 py-16 text-center" role="alert">
    <p class="text-sm font-medium text-ink">Template tidak bisa dibuka: {loadError}</p>
    <p class="text-sm text-ink-3">Mungkin sudah dihapus. Pilih template lain dari daftar.</p>
    <a href="#/templates" class="btn btn-secondary mt-2">Kembali ke daftar</a>
  </div>
{:else if !loaded}
  <p class="text-sm text-ink-3" role="status">Memuat template…</p>
{:else}
  <!-- header -->
  <div class="mb-4 flex flex-wrap items-center gap-x-4 gap-y-3 sm:mb-6">
    <div class="min-w-0 flex-1">
      <nav class="flex items-center gap-1.5 text-sm text-ink-3">
        <a href="#/templates" onclick={leave} class="link -my-2 inline-flex min-h-11 items-center">Template</a><span>
          /
        </span>
        <span class="truncate text-ink-2">{isNew && !meta ? 'Baru' : form.name}</span>
      </nav>
      <div class="mt-1 flex items-center gap-3">
        <h1 class="truncate text-xl font-medium sm:text-2xl">{form.name || 'Template baru'}</h1>
        {#if dirty}
          <span
            class="inline-flex shrink-0 items-center gap-1.5 rounded bg-amber-400/10 px-2 py-0.5 text-xs font-medium text-amber-300"
          >
            <span class="size-1.5 rounded-full bg-amber-400" aria-hidden="true"></span>Belum disimpan
          </span>
        {:else if meta}
          <span
            class="inline-flex shrink-0 items-center gap-1.5 rounded bg-emerald-400/10 px-2 py-0.5 text-xs font-medium text-emerald-300 max-sm:hidden"
          >
            <span class="size-1.5 rounded-full bg-emerald-400" aria-hidden="true"></span>{justSaved
              ? 'Tersimpan'
              : `Diubah ${relTime(meta.updated_at)}`}
          </span>
        {/if}
      </div>
    </div>
    <div class="flex w-full items-center gap-2 sm:w-auto">
      {#if meta}
        <button
          onclick={remove}
          class="btn btn-ghost text-red-300 hover:bg-red-500/10"
          title="Hapus template"
          aria-label="Hapus template"
        >
          <Icon name="trash" size={15} />
        </button>
        <a href="#/new?tpl={encodeURIComponent(meta.id)}" onclick={leave} class="btn btn-secondary">
          <Icon name="send" size={14} />Pakai
        </a>
      {/if}
      <button
        onclick={save}
        disabled={busy || (!dirty && !!meta)}
        class="btn btn-primary ml-auto min-w-28 sm:ml-0"
        title="Ctrl+S"
      >
        <Icon name="check" size={15} />{busy ? 'Menyimpan…' : 'Simpan'}
      </button>
    </div>
  </div>

  {#if error}
    <div
      class="mb-4 flex items-start gap-2 rounded-md border border-red-400/30 bg-red-400/10 px-3.5 py-2.5 text-sm text-red-300"
      role="alert"
    >
      <span class="font-medium">{error}</span>
    </div>
  {/if}

  <div class="grid items-start gap-4 sm:gap-5 xl:grid-cols-12">
    <!-- editor -->
    <div class="min-w-0 space-y-4 sm:space-y-5 xl:col-span-7">
      <section class="card p-4 sm:p-5">
        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label class="label" for="t-name">Nama</label>
            <input
              id="t-name"
              class="input font-mono {fieldErr.name ? 'border-red-400' : ''}"
              bind:value={form.name}
              maxlength="64"
              placeholder="pesanan-dikirim"
            />
            {#if fieldErr.name}<p class="mt-1 text-xs text-red-300">{fieldErr.name}</p>{:else}<p class="hint mt-1">
                Unik · dipakai sebagai <span class="font-mono">template_id</span> di API
              </p>{/if}
          </div>
          <div>
            <label class="label" for="t-desc">Keterangan <span class="hint">· opsional</span></label>
            <input
              id="t-desc"
              class="input"
              bind:value={form.description}
              maxlength="200"
              placeholder="Untuk apa template ini dipakai"
            />
          </div>
        </div>
      </section>

      <section class="card overflow-hidden">
        <BodyEditor
          bind:subject={form.subject}
          bind:body={form.body}
          bind:format={form.format}
          bind:waBody={form.wa_body}
          bind:waCustom
          bind:tab
          {fieldErr}
        />
      </section>

      {#if meta}
        <p class="text-xs break-all text-ink-3">
          ID <span class="font-mono">{meta.id}</span>{meta.created_by ? ` · dibuat oleh ${meta.created_by}` : ''}<span
            class="max-md:hidden"
          >
            · <kbd class="rounded border border-line px-1 font-sans">Ctrl</kbd>+<kbd
              class="rounded border border-line px-1 font-sans"
            >
              S
            </kbd> untuk menyimpan
          </span>
        </p>
      {/if}
    </div>

    <!-- pratinjau -->
    <aside class="min-w-0 space-y-4 xl:sticky xl:top-8 xl:col-span-5">
      <MessagePreview result={preview} bind:view name={sample.nama} loading={previewing} />

      <section class="card p-4">
        <h2 class="mb-1 text-xs font-medium text-ink-3">Data contoh</h2>
        <p class="hint mb-3">Hanya untuk pratinjau, tidak disimpan.</p>
        <div class="grid gap-2.5 sm:grid-cols-2">
          {#each chips as v (v)}
            <label class="block">
              <span class="mb-1 block font-mono text-[11px] text-ink-3">{v}</span>
              <input class="input py-1.5 text-sm" bind:value={sample[v]} placeholder={`[${v}]`} />
            </label>
          {/each}
        </div>
      </section>
    </aside>
  </div>
{/if}
