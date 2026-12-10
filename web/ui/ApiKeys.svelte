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

  // ---- buat key baru; key asli hanya tampil sekali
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

  // ---- salin key yang sudah ada (diambil utuh dari server saat diklik)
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
    if (!(await confirmDialog({ title: 'Cabut & hapus API key?', message: `Key "${k.name}" dihapus permanen dan layanan yang memakainya langsung ditolak (401).`, confirmText: 'Cabut & hapus', danger: true }))) return
    try {
      await api(`/api/ui/apikeys/${k.id}/revoke`, { method: 'POST' })
      if (created?.api_key.id === k.id) created = null
      load()
    } catch (err) {
      error = err.message
    }
  }
</script>

<div class="mb-3">
  <h1 class="text-xl font-semibold tracking-tight">API Key</h1>
  <p class="mt-1 text-sm text-ink-2">
    Kunci untuk header <code class="rounded bg-surface-2 px-1 py-0.5 font-mono text-xs">X-Api-Key</code> saat memanggil API.
    Buat satu key per layanan agar mudah dicabut. Lihat <a href="/docs/" target="_blank" rel="noopener" class="link">dokumentasi API</a>.
  </p>
</div>

<section class="card mb-4 p-4">
  <form onsubmit={create} class="flex flex-wrap items-end gap-3">
    <label class="min-w-56 flex-1">
      <span class="label">Nama key baru</span>
      <input class="input mt-1.5" bind:value={name} placeholder="mis. crm-billing" maxlength="64" required />
    </label>
    <button class="btn btn-primary" disabled={busy || !name.trim()}><Icon name="plus" size={15} />{busy ? 'Membuat…' : 'Buat API key'}</button>
  </form>
  {#if formError}<p class="mt-2 text-sm text-red-600 dark:text-red-400">{formError}</p>{/if}

  {#if created}
    <div class="mt-4 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-4">
      <p class="text-sm font-medium text-emerald-800 dark:text-emerald-300">
        Key “{created.api_key.name}” dibuat. Bisa disalin lagi kapan saja lewat tombol Salin di tabel.
      </p>
      <div class="mt-2.5 flex gap-2">
        <input id="new-key" readonly value={created.key} onfocus={(e) => e.currentTarget.select()}
          class="input font-mono text-xs" aria-label="API key baru" />
        <button type="button" onclick={copy} class="btn btn-secondary shrink-0">
          <Icon name={copied ? 'check' : 'copy'} size={14} />{copied ? 'Tersalin' : 'Salin'}
        </button>
        <button type="button" onclick={() => (created = null)} class="btn btn-ghost shrink-0">Tutup</button>
      </div>
    </div>
  {/if}
</section>

{#if error}<p class="mb-3 rounded-lg bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400">{error}</p>{/if}

<div class="mb-3 flex items-center justify-between">
  <h2 class="text-sm font-semibold">Aktif <span class="font-normal text-ink-3 tabular-nums">· {active.length}</span></h2>
  <span class="text-xs text-ink-3">Key yang dicabut langsung dihapus.</span>
</div>

<div class="card overflow-hidden">
  {#if active.length}
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="bg-surface-2/60">
          <tr><th class="th">Nama</th><th class="th">Key</th><th class="th">Dibuat</th><th class="th">Terakhir dipakai</th><th class="th text-right">Aksi</th></tr>
        </thead>
        <tbody class="divide-y divide-line">
          {#each active as k (k.id)}
            <tr class="transition hover:bg-surface-2/50">
              <td class="td">
                <span class="font-medium">{k.name}</span>
                <span class="block font-mono text-xs text-ink-3">{k.id.slice(0, 8)}</span>
              </td>
              <td class="td">
                <div class="flex items-center gap-2">
                  <span class="font-mono text-xs">{k.prefix ? `${k.prefix}…` : '—'}</span>
                    {#if k.copyable}
                      <button onclick={() => copyKey(k)} class="btn btn-ghost px-1.5 py-1 text-xs" title="Salin key utuh" aria-label="Salin key {k.name}">
                        <Icon name={copiedId === k.id ? 'check' : 'copy'} size={13} />{copiedId === k.id ? 'Tersalin' : 'Salin'}
                      </button>
                    {:else}
                      <span class="text-xs text-ink-3" title="Key lama: hanya hash yang tersimpan. Buat key baru lalu cabut yang lama.">tidak bisa disalin</span>
                    {/if}
                </div>
              </td>
              <td class="td text-xs whitespace-nowrap">{fmtTime(k.created_at)}</td>
              <td class="td text-xs whitespace-nowrap">{k.last_used_at ? fmtTime(k.last_used_at) : 'Belum pernah'}</td>
              <td class="td text-right">
                <button onclick={() => revoke(k)} class="btn btn-danger py-1 text-xs"><Icon name="trash" size={13} />Cabut & hapus</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else}
    <div class="grid place-items-center gap-2 px-4 py-14 text-center">
      <span class="grid size-11 place-items-center rounded-full bg-surface-2 text-ink-3"><Icon name="key" size={20} /></span>
      <p class="text-sm font-medium">{loaded ? 'Belum ada API key aktif' : 'Memuat…'}</p>
    </div>
  {/if}
</div>
