<script>
  import { confirmDialog } from './dialog.svelte.js'
  import { onMount } from 'svelte'
  import { api, fmtTime } from './api.js'
  import Icon from './Icon.svelte'

  let items = $state([])
  let loaded = $state(false)
  let error = $state('')
  const active = $derived(items)

  async function load() {
    try {
      items = (await api('/api/ui/apikeys')).items ?? []
      error = ''
    } catch (e) {
      error = e.message
    }
    loaded = true
  }
  onMount(load)

  // buat key baru; key asli hanya tampil sekali
  let name = $state('')
  let busy = $state(false)
  let formError = $state('')
  let created = $state(null) // { key, api_key }
  let copied = $state(false)

  async function create(e) {
    e.preventDefault()
    busy = true
    formError = ''
    try {
      created = await api('/api/ui/apikeys', { method: 'POST', body: { name } })
      copied = false
      name = ''
      load()
    } catch (err) {
      formError = err.message
    } finally {
      busy = false
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(created.key)
      copied = true
    } catch {
      document.getElementById('new-key')?.select()
    }
  }

  // salin key yang sudah ada (diambil utuh dari server saat diklik)
  let copiedId = $state('')
  async function copyKey(k) {
    try {
      const { key } = await api(`/api/ui/apikeys/${k.id}/reveal`, { method: 'POST' })
      await navigator.clipboard.writeText(key)
      copiedId = k.id
      setTimeout(() => copiedId === k.id && (copiedId = ''), 2000)
    } catch (err) {
      error = err.message
    }
  }

  async function revoke(k) {
    if (
      !(await confirmDialog({
        title: 'Cabut dan hapus API key?',
        message: `Key "${k.name}" dihapus permanen dan layanan yang memakainya langsung ditolak (401).`,
        confirmText: 'Cabut dan hapus',
        danger: true,
      }))
    )
      return
    try {
      await api(`/api/ui/apikeys/${k.id}/revoke`, { method: 'POST' })
      if (created?.api_key.id === k.id) created = null
      load()
    } catch (err) {
      error = err.message
    }
  }
</script>

<div class="mb-4 sm:mb-6">
  <h1 class="text-xl font-medium sm:text-2xl">API Key</h1>
  <p class="mt-1 max-w-2xl text-sm text-ink-3">
    Kunci untuk header <code class="rounded bg-surface-2 px-1 py-0.5 font-mono text-xs">X-Api-Key</code> saat memanggil
    API. Buat satu key per layanan agar mudah dicabut. Lihat
    <a href="/docs/" target="_blank" rel="noopener" class="act">
      dokumentasi API<span class="sr-only"> (tab baru)</span>
    </a>.
  </p>
</div>

<section class="card mb-4 p-4">
  <form onsubmit={create} class="flex flex-wrap items-end gap-3">
    <label class="w-full min-w-0 sm:w-auto sm:min-w-56 sm:flex-1">
      <span class="label">Nama key baru</span>
      <input class="input" bind:value={name} placeholder="mis. crm-billing" maxlength="64" required />
    </label>
    <button class="btn btn-primary max-sm:w-full" disabled={busy || !name.trim()}>
      <Icon name="plus" size={15} />{busy ? 'Membuat…' : 'Buat API key'}
    </button>
  </form>
  {#if formError}<p class="mt-2 text-sm text-red-300" role="alert">{formError}</p>{/if}

  {#if created}
    <div class="mt-4 rounded-md border border-emerald-400/30 bg-emerald-400/10 p-4" role="status">
      <p class="text-sm font-medium text-emerald-300">
        Key “{created.api_key.name}” dibuat. Bisa disalin lagi kapan saja lewat tombol Salin di tabel.
      </p>
      <div class="mt-2.5 flex flex-wrap gap-2">
        <input
          id="new-key"
          readonly
          value={created.key}
          onfocus={(e) => e.currentTarget.select()}
          class="input w-full min-w-0 font-mono text-xs sm:w-auto sm:flex-1"
          aria-label="API key baru"
        />
        <button type="button" onclick={copy} class="btn btn-secondary shrink-0">
          <Icon name={copied ? 'check' : 'copy'} size={14} />{copied ? 'Tersalin' : 'Salin'}
        </button>
        <button type="button" onclick={() => (created = null)} class="btn btn-ghost shrink-0">Tutup</button>
      </div>
    </div>
  {/if}
</section>

{#if error}<p class="mb-3 rounded-md bg-red-400/10 px-3 py-2 text-sm text-red-300" role="alert">{error}</p>{/if}

<div class="mb-3 flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
  <h2 class="text-sm font-medium">Aktif <span class="font-normal text-ink-3 tabular-nums">{active.length}</span></h2>
  <span class="text-xs text-ink-3">Key yang dicabut langsung dihapus.</span>
</div>

<div class="card overflow-hidden">
  {#if active.length}
    <!-- ponsel: satu blok per key -->
    <ul class="divide-y divide-line md:hidden">
      {#each active as k (k.id)}
        <li class="px-4 py-3 text-sm">
          <p class="font-medium text-ink">{k.name}</p>
          <p class="mt-0.5 font-mono text-xs text-ink-3">{k.prefix ? `${k.prefix}…` : k.id.slice(0, 8)}</p>
          <p class="mt-1 text-xs text-ink-3">
            Dibuat {fmtTime(k.created_at)} · {k.last_used_at
              ? `dipakai ${fmtTime(k.last_used_at)}`
              : 'belum pernah dipakai'}
          </p>
          <div class="mt-2 flex flex-wrap gap-2">
            {#if k.copyable}
              <button onclick={() => copyKey(k)} class="btn btn-secondary text-xs" aria-label="Salin key {k.name}">
                <Icon name={copiedId === k.id ? 'check' : 'copy'} size={13} />{copiedId === k.id ? 'Tersalin' : 'Salin'}
              </button>
            {:else}
              <span class="self-center text-xs text-ink-3">Key lama, tidak bisa disalin</span>
            {/if}
            <button onclick={() => revoke(k)} class="btn btn-danger ml-auto text-xs">
              <Icon name="trash" size={13} />Cabut
            </button>
          </div>
        </li>
      {/each}
    </ul>

    <div class="hidden overflow-x-auto md:block">
      <table class="w-full text-sm">
        <thead class="bg-surface-2">
          <tr>
            <th class="th">Nama</th><th class="th">Key</th><th class="th">Dibuat</th><th class="th">
              Terakhir dipakai
            </th><th class="th text-right">Aksi</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-line">
          {#each active as k (k.id)}
            <tr class="transition hover:bg-surface-2">
              <td class="td">
                <span class="font-medium text-ink">{k.name}</span>
                <span class="block font-mono text-xs text-ink-3">{k.id.slice(0, 8)}</span>
              </td>
              <td class="td">
                <div class="flex items-center gap-2">
                  <span class="font-mono text-xs">{k.prefix ? `${k.prefix}…` : '–'}</span>
                  {#if k.copyable}
                    <button
                      onclick={() => copyKey(k)}
                      class="btn btn-ghost px-2 text-xs"
                      title="Salin key utuh"
                      aria-label="Salin key {k.name}"
                    >
                      <Icon name={copiedId === k.id ? 'check' : 'copy'} size={13} />{copiedId === k.id
                        ? 'Tersalin'
                        : 'Salin'}
                    </button>
                  {:else}
                    <span
                      class="text-xs text-ink-3"
                      title="Key lama: hanya hash yang tersimpan. Buat key baru lalu cabut yang lama."
                    >
                      tidak bisa disalin
                    </span>
                  {/if}
                </div>
              </td>
              <td class="td text-xs whitespace-nowrap">{fmtTime(k.created_at)}</td>
              <td class="td text-xs whitespace-nowrap">{k.last_used_at ? fmtTime(k.last_used_at) : 'Belum pernah'}</td>
              <td class="td text-right">
                <button onclick={() => revoke(k)} class="btn btn-danger text-xs">
                  <Icon name="trash" size={13} />Cabut dan hapus
                </button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else}
    <div class="grid place-items-center gap-2 px-4 py-14 text-center" role={loaded ? undefined : 'status'}>
      <p class="text-sm font-medium text-ink">{loaded ? 'Belum ada API key aktif' : 'Memuat API key…'}</p>
      {#if loaded}<p class="text-sm text-ink-3">
          Beri nama key di form atas, misalnya nama layanan yang akan memakainya.
        </p>{/if}
    </div>
  {/if}
</div>
