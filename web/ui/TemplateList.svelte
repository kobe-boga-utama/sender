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
      (t) =>
        match(t, filter) &&
        (!s || [t.name, t.description, t.subject, ...t.variables].some((x) => x?.toLowerCase().includes(s))),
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
        body: {
          name,
          description: t.description,
          subject: t.subject,
          body: t.body,
          format: t.format,
          wa_body: t.wa_body,
        },
      })
      location.hash = `#/templates/${c.id}`
    } catch (err) {
      error = err.message
    }
  }
</script>

<div class="mb-4 flex flex-wrap items-end justify-between gap-4 sm:mb-6">
  <div>
    <h1 class="text-xl font-medium sm:text-2xl">Template</h1>
    <p class="mt-1 max-w-2xl text-sm text-ink-3">
      Isi broadcast siap pakai untuk WhatsApp dan Email sekaligus. Pilih di form broadcast, atau kirim
      <code class="rounded bg-surface-2 px-1 py-0.5 font-mono text-xs">template_id</code> lewat API.
    </p>
  </div>
  <a href="#/templates/new" class="btn btn-primary w-full sm:w-auto"><Icon name="plus" size={15} />Template baru</a>
</div>

{#if error}<p class="mb-4 rounded-md bg-red-400/10 px-3 py-2 text-sm text-red-300" role="alert">
    Template gagal dimuat: {error}. Muat ulang halaman untuk mencoba lagi.
  </p>{/if}

{#if !loaded}
  <p class="text-sm text-ink-3" role="status">Memuat template…</p>
{:else if items.length === 0}
  <!-- kosong: ajak mulai dari contoh -->
  <section class="card overflow-hidden">
    <div class="border-b border-line px-4 py-10 text-center sm:px-6">
      <h2 class="text-lg font-medium">Belum ada template</h2>
      <p class="mx-auto mt-1 max-w-md text-sm text-ink-3">
        Simpan isi pesan yang sering dipakai sekali, lalu kirim ke ribuan penerima cukup dengan memilihnya.
      </p>
      <a href="#/templates/new" class="btn btn-primary mt-5"><Icon name="plus" size={15} />Buat template kosong</a>
    </div>
    <div class="p-4 sm:p-6">
      <p class="mb-3 text-xs font-medium text-ink-3">Atau mulai dari contoh</p>
      <div class="grid gap-3 md:grid-cols-3">
        {#each STARTERS as s}
          <a
            href="#/templates/new?starter={s.key}"
            class="group rounded-md border border-line p-4 transition hover:border-line-2 hover:bg-surface-2"
          >
            <p class="text-sm font-medium text-ink">{s.title}</p>
            <p class="mt-1 text-xs text-ink-3">{s.blurb}</p>
            <p
              class="mt-3 text-xs font-medium text-ink underline decoration-line-2 underline-offset-[3px] group-hover:decoration-ink"
            >
              Pakai contoh ini
            </p>
          </a>
        {/each}
      </div>
    </div>
  </section>
{:else}
  <!-- toolbar -->
  <div class="mb-4 flex flex-wrap items-center gap-3">
    <div class="relative w-full min-w-0 sm:w-auto sm:min-w-60 sm:flex-1 sm:max-w-sm">
      <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3">
        <Icon name="search" size={15} />
      </span>
      <input
        class="input pl-9"
        bind:value={q}
        placeholder="Cari nama, subject, atau variabel…"
        aria-label="Cari template"
      />
    </div>
    <div
      class="flex max-w-full gap-1 overflow-x-auto rounded-md border border-line bg-surface p-1"
      role="tablist"
      aria-label="Saring template"
    >
      {#each FILTERS as [key, label]}
        <button
          role="tab"
          aria-selected={filter === key}
          onclick={() => (filter = key)}
          class="shrink-0 rounded px-2.5 py-1 text-xs font-medium whitespace-nowrap transition {filter === key
            ? 'bg-surface-3 text-ink'
            : 'text-ink-3 hover:text-ink'}"
        >
          {label} <span class="tabular-nums opacity-60">{count(key)}</span>
        </button>
      {/each}
    </div>
  </div>

  {#if shown.length}
    <div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
      {#each shown as t (t.id)}
        <div class="card group relative flex flex-col overflow-hidden transition hover:border-line-2">
          <a href="#/templates/{t.id}" class="absolute inset-0 z-0" aria-label="Edit {t.name}"></a>

          <!-- cuplikan isi -->
          <div class="relative h-28 overflow-hidden border-b border-line bg-surface-2 px-4 pt-3.5" aria-hidden="true">
            <div
              class="max-w-[90%] rounded-md rounded-tl-none bg-surface px-3 py-2 text-xs leading-relaxed whitespace-pre-line text-ink-2"
            >
              {snippet(t)}
            </div>
            <div
              class="pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-gradient-to-t from-surface to-transparent"
            ></div>
          </div>

          <div class="flex flex-1 flex-col p-4">
            <div class="flex items-start gap-2">
              <div class="min-w-0 flex-1">
                <h3 class="truncate text-sm font-medium text-ink">{t.name}</h3>
                <p class="mt-0.5 truncate text-xs text-ink-3">{t.description || t.subject}</p>
              </div>
              <div class="flex shrink-0 items-center gap-1.5 text-ink-3" title="WhatsApp dan Email">
                <Icon name="chat" size={13} /><Icon name="mail" size={13} />
              </div>
            </div>

            <div class="mt-3 flex flex-wrap gap-1">
              {#if t.format === 'html'}<span class="chip">HTML</span>{/if}
              {#if t.wa_body}<span class="chip">Isi WA khusus</span>{/if}
              {#each t.variables.slice(0, 4) as v}<span
                  class="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-ink-2"
                >
                  {v}
                </span>{/each}
              {#if t.variables.length > 4}<span class="px-1 text-[11px] text-ink-3">
                  +{t.variables.length - 4}
                </span>{/if}
            </div>

            <div class="mt-auto flex items-center gap-2 pt-4">
              <span class="text-xs text-ink-3" title={t.updated_at}>Diubah {relTime(t.updated_at)}</span>
              <div class="relative z-10 ml-auto flex gap-1">
                <button
                  onclick={(e) => duplicate(t, e)}
                  class="btn btn-ghost size-9 p-0 text-xs"
                  title="Duplikat"
                  aria-label="Duplikat {t.name}"
                >
                  <Icon name="copy" size={14} />
                </button>
                <a href="#/new?tpl={encodeURIComponent(t.id)}" class="btn btn-secondary text-xs">
                  <Icon name="send" size={12} />Pakai
                </a>
              </div>
            </div>
          </div>
        </div>
      {/each}
    </div>
  {:else}
    <div class="card grid place-items-center gap-2 px-4 py-14 text-center">
      <p class="text-sm font-medium text-ink">Tidak ada template yang cocok</p>
      <p class="text-sm text-ink-3">Coba kata kunci lain, atau tampilkan semua template.</p>
      <button onclick={() => ((q = ''), (filter = 'all'))} class="btn btn-secondary mt-1 text-xs">
        Tampilkan semua
      </button>
    </div>
  {/if}
{/if}
