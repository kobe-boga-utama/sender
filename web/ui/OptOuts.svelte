<script>
  // Daftar alamat yang tidak dikirimi lagi: unsubscribe, balasan STOP, hard bounce email, atau manual.
  import { onMount } from 'svelte'
  import { api, fmtTime } from './api.js'
  import { confirmDialog } from './dialog.svelte.js'
  import Icon from './Icon.svelte'
  import SelectMenu from './SelectMenu.svelte'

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
  const CHANNELS = [
    { value: 'wa', label: 'WhatsApp' },
    { value: 'email', label: 'Email' },
  ]
  const channelOptions = [{ value: '', label: 'Semua kanal' }, { divider: true }, ...CHANNELS]
  const reasonOptions = [
    { value: '', label: 'Semua alasan' },
    { divider: true },
    ...Object.entries(REASONS).map(([value, label]) => ({ value, label })),
  ]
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
    const msg =
      o.reason === 'bounce'
        ? 'Alamat ini pernah bounce permanen. Hapus hanya bila alamatnya sudah diperbaiki, karena bounce berulang merusak reputasi pengirim.'
        : 'Alamat akan dikirimi broadcast lagi. Pastikan penerima memang setuju.'
    if (
      !(await confirmDialog({
        title: `Izinkan ${o.address} lagi?`,
        message: msg,
        confirmText: 'Hapus dari opt-out',
        danger: true,
      }))
    )
      return
    try {
      await api(`/api/v1/optouts/${o.channel}/${encodeURIComponent(o.address)}`, { method: 'DELETE' })
      load()
    } catch (err) {
      error = err.message
    }
  }
</script>

<section class="card mb-3 p-4">
  <form onsubmit={add} class="flex flex-wrap items-end gap-2">
    <div class="max-sm:w-full">
      <span class="label" aria-hidden="true">Kanal</span>
      <SelectMenu label="Kanal" options={CHANNELS} value={addCh} onchange={(v) => (addCh = v)} />
    </div>
    <label class="w-full min-w-0 sm:w-auto sm:min-w-56 sm:flex-1">
      <span class="label">Blokir alamat</span>
      <input
        class="input"
        bind:value={addAddr}
        inputmode={addCh === 'wa' ? 'tel' : 'email'}
        placeholder={addCh === 'wa' ? '08xx…' : 'email@contoh.id'}
        required
      />
    </label>
    <button class="btn btn-secondary max-sm:w-full" disabled={!addAddr.trim()}>
      <Icon name="ban" size={14} />Blokir alamat
    </button>
  </form>
</section>

<div class="mb-3 flex flex-wrap items-center gap-2">
  <div class="relative w-full min-w-0 sm:w-auto sm:min-w-48 sm:flex-1">
    <span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3">
      <Icon name="search" size={15} />
    </span>
    <input class="input pl-9" placeholder="Cari alamat…" bind:value={q} oninput={reload} aria-label="Cari alamat" />
  </div>
  <div class="min-w-0 flex-1 sm:flex-none">
    <SelectMenu
      label="Kanal"
      options={channelOptions}
      value={channel}
      onchange={(v) => {
        channel = v
        reload()
      }}
    />
  </div>
  <div class="min-w-0 flex-1 sm:flex-none">
    <SelectMenu
      label="Alasan"
      align="right"
      options={reasonOptions}
      value={reason}
      onchange={(v) => {
        reason = v
        reload()
      }}
    />
  </div>
</div>

{#if error}<p class="mb-3 rounded-md bg-red-400/10 px-3 py-2 text-sm text-red-300" role="alert">{error}</p>{/if}

<div class="card overflow-hidden">
  {#if items.length}
    <table class="w-full text-sm">
      <thead class="bg-surface-2">
        <tr>
          <th class="th">Alamat</th><th class="th hidden md:table-cell">Kanal</th><th class="th">Alasan</th><th
            class="th hidden md:table-cell"
          >
            Sejak
          </th><th class="th"><span class="sr-only">Aksi</span></th>
        </tr>
      </thead>
      <tbody class="divide-y divide-line">
        {#each items as o (o.channel + o.address)}
          <tr class="hover:bg-surface-2">
            <td class="td max-w-0 md:max-w-none">
              <span class="mono block truncate text-xs text-ink">{o.address}</span><span
                class="mt-0.5 flex items-center gap-1 text-xs text-ink-3 md:hidden"
              >
                <Icon name={o.channel === 'wa' ? 'chat' : 'mail'} size={12} />{o.channel === 'wa'
                  ? 'WhatsApp'
                  : 'Email'} · {fmtTime(o.created_at)}
              </span>
            </td>
            <td class="td hidden md:table-cell">
              <span class="inline-flex items-center gap-1.5 text-ink-2">
                <Icon name={o.channel === 'wa' ? 'chat' : 'mail'} size={14} />{o.channel === 'wa'
                  ? 'WhatsApp'
                  : 'Email'}
              </span>
            </td>
            <td class="td">
              <span
                class="rounded px-2 py-px text-[11px] font-medium whitespace-nowrap {o.reason === 'bounce'
                  ? 'bg-red-400/10 text-red-300'
                  : 'bg-amber-400/10 text-amber-300'}"
              >
                {REASONS[o.reason] ?? o.reason}
              </span>
            </td>
            <td class="td hidden text-xs whitespace-nowrap text-ink-2 md:table-cell">{fmtTime(o.created_at)}</td>
            <td class="td text-right">
              <button onclick={() => remove(o)} class="act text-xs whitespace-nowrap">Izinkan lagi</button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <div class="grid place-items-center gap-2 px-4 py-14 text-center" role={loaded ? undefined : 'status'}>
      <p class="text-sm font-medium text-ink">{loaded ? 'Tidak ada alamat opt-out' : 'Memuat daftar opt-out…'}</p>
      {#if loaded}<p class="max-w-md text-sm text-ink-3">
          Alamat masuk ke sini saat penerima berhenti berlangganan, email memantul, atau Anda blokir lewat form di atas.
        </p>{/if}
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
{/if}
