<script>
  import { onMount } from 'svelte'
  import { api } from './api.js'
  import { stripHtml, relTime } from './format.js'
  import { STARTERS } from './starters.js'
  import Icon from './Icon.svelte'

  let items = $state([])
  let loaded = $state(false)
  let error = $state('')
  let q = $state('')
  let filter = $state('all') // all | html | text | wa

  onMount(async () => {
    try {
      items = (await api('/api/v1/templates')).items ?? []
    } catch (e) {
      error = e.message
    }
    loaded = true
  })

  const FILTERS = [
    ['all', 'Semua'],
    ['html', 'Email HTML'],
    ['text', 'Teks'],
    ['wa', 'Isi WA khusus'],
  ]
  const count = (f) => items.filter((t) => match(t, f)).length
  const match = (t, f) => f === 'all' || (f === 'wa' ? !!t.wa_body : t.format === f)

  const shown = $derived.by(() => {
    const s = q.trim().toLowerCase()
    return items.filter(
      (t) => match(t, filter) && (!s || [t.name, t.description, t.subject, ...t.variables].some((x) => x?.toLowerCase().includes(s))),
    )
  })

  const snippet = (t) => (t.wa_body || (t.format === 'html' ? stripHtml(t.body) : t.body)).slice(0, 220)

  async function duplicate(t, e) {
    e.stopPropagation()
    const names = new Set(items.map((x) => x.name))
    let name = `${t.name}-salinan`
    for (let i = 2; names.has(name); i++) name = `${t.name}-salinan-${i}`
    try {
      const c = await api('/api/v1/templates', {
        method: 'POST',
        body: { name, description: t.description, subject: t.subject, body: t.body, format: t.format, wa_body: t.wa_body },
      })
      location.hash = `#/templates/${c.id}`
    } catch (err) {
      error = err.message
    }
  }
</script>

<div class="mb-3 flex flex-wrap items-end justify-between gap-4">
  <div>
    <h1 class="text-xl font-semibold tracking-tight">Template</h1>
    <p class="mt-1 max-w-2xl text-sm text-ink-2">
      Isi broadcast siap pakai untuk WhatsApp dan Email sekaligus. Pilih di form broadcast, atau kirim
      <code class="rounded bg-surface-2 px-1 py-0.5 font-mono text-xs">template_id</code> lewat API.
    </p>
  </div>
  <a href="#/templates/new" class="btn btn-primary"><Icon name="plus" size={15} />Template baru</a>
</div>

{#if error}<p class="mb-4 rounded-lg bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400">{error}</p>{/if}

{#if !loaded}
  <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
    {#each Array(3) as _}<div class="card h-56 animate-pulse bg-surface-2/50"></div>{/each}
  </div>
{:else if items.length === 0}
  <!-- kosong: ajak mulai dari contoh -->
  <section class="card overflow-hidden">
    <div class="border-b border-line bg-gradient-to-br from-brand-soft to-transparent px-6 py-10 text-center">
      <span class="mx-auto grid size-12 place-items-center rounded-2xl bg-brand text-brand-ink shadow-sm"><Icon name="file" size={22} /></span>
      <h2 class="mt-4 text-lg font-semibold tracking-tight">Belum ada template</h2>
      <p class="mx-auto mt-1 max-w-md text-sm text-ink-2">Simpan isi pesan yang sering dipakai sekali, lalu kirim ke ribuan penerima cukup dengan memilihnya.</p>
      <a href="#/templates/new" class="btn btn-primary mt-5"><Icon name="plus" size={15} />Buat dari kosong</a>
    </div>
    <div class="p-6">
      <p class="mb-3 flex items-center gap-1.5 text-xs font-medium tracking-wide text-ink-3 uppercase"><Icon name="sparkle" size={13} />Atau mulai dari contoh</p>
      <div class="grid gap-3 sm:grid-cols-3">
        {#each STARTERS as s}
          <a href="#/templates/new?starter={s.key}" class="group rounded-xl border border-line p-4 transition hover:border-brand/50 hover:bg-brand-soft/40">
            <p class="text-sm font-medium">{s.title}</p>
            <p class="mt-1 text-xs text-ink-3">{s.blurb}</p>
            <p class="mt-3 inline-flex items-center gap-1 text-xs font-medium text-brand">Pakai contoh <Icon name="arrow" size={12} /></p>
          </a>
        {/each}
      </div>
    </div>
  </section>
{:else}
  <!-- toolbar -->
  <div class="mb-4 flex flex-wrap items-center gap-3">
    <div class="relative min-w-60 flex-1 sm:max-w-sm">
      <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3"><Icon name="search" size={15} /></span>
      <input class="input pl-9" bind:value={q} placeholder="Cari nama, subject, atau variabel…" aria-label="Cari template" />
    </div>
    <div class="flex flex-wrap gap-1 rounded-lg border border-line bg-surface p-1" role="tablist">
      {#each FILTERS as [key, label]}
        <button role="tab" aria-selected={filter === key} onclick={() => (filter = key)}
          class="cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium transition {filter === key ? 'bg-surface-2 text-ink shadow-sm' : 'text-ink-3 hover:text-ink'}">
          {label} <span class="tabular-nums opacity-60">{count(key)}</span>
        </button>
      {/each}
    </div>
  </div>

  {#if shown.length}
    <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
      {#each shown as t (t.id)}
        <div class="card group relative flex flex-col overflow-hidden transition hover:-translate-y-0.5 hover:border-brand/40 hover:shadow-md">
          <a href="#/templates/{t.id}" class="absolute inset-0 z-0" aria-label="Edit {t.name}"></a>

          <!-- cuplikan isi -->
          <div class="relative h-28 overflow-hidden border-b border-line bg-surface-2/60 px-4 pt-3.5">
            <div class="max-w-[90%] rounded-lg rounded-tl-none bg-surface px-3 py-2 text-xs leading-relaxed whitespace-pre-line text-ink-2 shadow-sm">
              {snippet(t)}
            </div>
            <div class="pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-gradient-to-t from-surface to-transparent"></div>
          </div>

          <div class="flex flex-1 flex-col p-4">
            <div class="flex items-start gap-2">
              <div class="min-w-0 flex-1">
                <h3 class="truncate text-sm font-semibold">{t.name}</h3>
                <p class="mt-0.5 truncate text-xs text-ink-3">{t.description || t.subject}</p>
              </div>
              <div class="flex shrink-0 items-center gap-1 text-ink-3" title="WhatsApp + Email">
                <span class="grid size-6 place-items-center rounded-md bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"><Icon name="chat" size={12} /></span>
                <span class="grid size-6 place-items-center rounded-md bg-sky-500/10 text-sky-600 dark:text-sky-400"><Icon name="mail" size={12} /></span>
              </div>
            </div>

            <div class="mt-3 flex flex-wrap gap-1">
              {#if t.format === 'html'}<span class="rounded-md bg-violet-500/10 px-1.5 py-0.5 text-[11px] font-medium text-violet-700 dark:text-violet-300">HTML</span>{/if}
              {#if t.wa_body}<span class="rounded-md bg-emerald-500/10 px-1.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300">Isi WA khusus</span>{/if}
              {#each t.variables.slice(0, 4) as v}<span class="rounded-md bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-ink-2">{v}</span>{/each}
              {#if t.variables.length > 4}<span class="px-1 text-[11px] text-ink-3">+{t.variables.length - 4}</span>{/if}
            </div>

            <div class="mt-auto flex items-center gap-2 pt-4">
              <span class="text-xs text-ink-3" title={t.updated_at}>Diubah {relTime(t.updated_at)}</span>
              <div class="relative z-10 ml-auto flex gap-1 opacity-100 transition sm:opacity-0 sm:group-focus-within:opacity-100 sm:group-hover:opacity-100">
                <button onclick={(e) => duplicate(t, e)} class="btn btn-ghost px-2 py-1 text-xs" title="Duplikat"><Icon name="copy" size={13} /></button>
                <a href="#/new?tpl={encodeURIComponent(t.id)}" class="btn btn-secondary px-2.5 py-1 text-xs"><Icon name="send" size={12} />Pakai</a>
              </div>
            </div>
          </div>
        </div>
      {/each}
    </div>
  {:else}
    <div class="card grid place-items-center gap-2 px-4 py-14 text-center">
      <span class="grid size-11 place-items-center rounded-full bg-surface-2 text-ink-3"><Icon name="search" size={18} /></span>
      <p class="text-sm font-medium">Tidak ada template yang cocok</p>
      <button onclick={() => ((q = ''), (filter = 'all'))} class="btn btn-ghost text-xs">Reset pencarian</button>
    </div>
  {/if}
{/if}
