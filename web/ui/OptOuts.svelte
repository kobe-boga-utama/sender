<script>
  // Daftar alamat yang tidak dikirimi lagi: unsubscribe, balasan STOP, hard bounce email, atau manual.
  import { onMount } from 'svelte'
  import { api, fmtTime } from './api.js'
  import { confirmDialog } from './dialog.svelte.js'
  import Icon from './Icon.svelte'

  const PAGE = 50
  const REASONS = { unsubscribe: 'Link unsubscribe', stop: 'Balasan STOP', bounce: 'Bounce email', manual: 'Manual' }
  let items = $state([])
  let total = $state(0)
  let channel = $state('')
  let reason = $state('')
  let q = $state('')
  let offset = $state(0)
  let loaded = $state(false)
  let error = $state('')

  async function load() {
    const p = new URLSearchParams({ limit: PAGE, offset })
    if (channel) p.set('channel', channel)
    if (reason) p.set('reason', reason)
    if (q.trim()) p.set('q', q.trim())
    try {
      const r = await api(`/api/v1/optouts?${p}`)
      items = r.items ?? []
      total = r.total
      error = ''
    } catch (e) {
      error = e.message
    }
    loaded = true
  }
  onMount(load)
  const reload = () => {
    offset = 0
    load()
  }

  let addCh = $state('wa')
  let addAddr = $state('')
  async function add(e) {
    e.preventDefault()
    try {
      await api('/api/v1/optouts', { method: 'POST', body: { channel: addCh, address: addAddr } })
      addAddr = ''
      reload()
    } catch (err) {
      error = err.message
    }
  }

  async function remove(o) {
    const msg = o.reason === 'bounce'
      ? 'Alamat ini pernah bounce permanen. Hapus hanya bila alamatnya sudah diperbaiki, karena bounce berulang merusak reputasi pengirim.'
      : 'Alamat akan dikirimi broadcast lagi. Pastikan penerima memang setuju.'
    if (!(await confirmDialog({ title: `Izinkan ${o.address} lagi?`, message: msg, confirmText: 'Hapus dari opt-out', danger: true }))) return
    try {
      await api(`/api/v1/optouts/${o.channel}/${encodeURIComponent(o.address)}`, { method: 'DELETE' })
      load()
    } catch (err) {
      error = err.message
    }
  }
</script>

<section class="card mb-3 p-3">
  <form onsubmit={add} class="flex flex-wrap items-end gap-2">
    <label><span class="label">Kanal</span>
      <select class="input w-auto" bind:value={addCh}><option value="wa">WhatsApp</option><option value="email">Email</option></select></label>
    <label class="min-w-56 flex-1"><span class="label">Blokir alamat</span>
      <input class="input" bind:value={addAddr} placeholder={addCh === 'wa' ? '0812…' : 'nama@contoh.id'} required /></label>
    <button class="btn btn-secondary" disabled={!addAddr.trim()}><Icon name="ban" size={14} />Tambahkan</button>
  </form>
</section>

<div class="mb-3 flex flex-wrap items-center gap-2">
  <div class="relative min-w-48 flex-1">
    <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3"><Icon name="search" size={15} /></span>
    <input class="input pl-9" placeholder="Cari alamat…" bind:value={q} oninput={reload} aria-label="Cari alamat" />
  </div>
  <select class="input w-auto" bind:value={channel} onchange={reload} aria-label="Kanal">
    <option value="">Semua kanal</option><option value="wa">WhatsApp</option><option value="email">Email</option>
  </select>
  <select class="input w-auto" bind:value={reason} onchange={reload} aria-label="Alasan">
    <option value="">Semua alasan</option>
    {#each Object.entries(REASONS) as [k, l]}<option value={k}>{l}</option>{/each}
  </select>
</div>

{#if error}<p class="mb-3 rounded-lg bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400">{error}</p>{/if}

<div class="card overflow-hidden">
  {#if items.length}
    <table class="w-full text-sm">
      <thead class="bg-surface-2/60"><tr><th class="th">Alamat</th><th class="th">Kanal</th><th class="th">Alasan</th><th class="th">Sejak</th><th class="th"></th></tr></thead>
      <tbody class="divide-y divide-line">
        {#each items as o (o.channel + o.address)}
          <tr class="hover:bg-surface-2/50">
            <td class="td font-mono text-xs">{o.address}</td>
            <td class="td"><span class="inline-flex items-center gap-1.5 text-ink-2"><Icon name={o.channel === 'wa' ? 'chat' : 'mail'} size={14} />{o.channel === 'wa' ? 'WhatsApp' : 'Email'}</span></td>
            <td class="td"><span class="rounded-full px-2 py-px text-[11px] font-medium {o.reason === 'bounce' ? 'bg-red-500/10 text-red-700 dark:text-red-300' : 'bg-amber-500/10 text-amber-700 dark:text-amber-300'}">{REASONS[o.reason] ?? o.reason}</span></td>
            <td class="td text-xs whitespace-nowrap text-ink-2">{fmtTime(o.created_at)}</td>
            <td class="td text-right"><button onclick={() => remove(o)} class="text-xs font-medium text-brand hover:underline">Izinkan lagi</button></td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <div class="grid place-items-center gap-2 px-4 py-14 text-center">
      <span class="grid size-11 place-items-center rounded-full bg-surface-2 text-ink-3"><Icon name="ban" size={20} /></span>
      <p class="text-sm font-medium">{loaded ? 'Tidak ada alamat opt-out' : 'Memuat…'}</p>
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
{/if}
