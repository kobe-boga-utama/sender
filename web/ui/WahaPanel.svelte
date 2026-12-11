<script>
  import { confirmDialog } from './dialog.svelte.js'
  import { onMount, onDestroy } from 'svelte'
  import { api } from './api.js'
  import Icon from './Icon.svelte'
  import { relTime } from './format.js'

  let info = $state(null)
  let error = $state('')

  async function load() {
    try {
      info = await api('/api/ui/waha')
      error = ''
    } catch (e) {
      error = e.message
    }
  }

  onMount(() => {
    load()
    const t = setInterval(load, 10000)
    return () => clearInterval(t)
  })

  const STYLE = {
    WORKING: 'bg-emerald-500/10 text-emerald-700 ring-emerald-500/25 dark:text-emerald-300',
    SCAN_QR_CODE: 'bg-amber-500/10 text-amber-700 ring-amber-500/25 dark:text-amber-300',
    STARTING: 'bg-sky-500/10 text-sky-700 ring-sky-500/20 dark:text-sky-300',
    STOPPED: 'bg-slate-500/10 text-slate-600 ring-slate-500/20 dark:text-slate-300',
    FAILED: 'bg-red-500/10 text-red-700 ring-red-500/20 dark:text-red-300',
  }
  const HINT = {
    SCAN_QR_CODE: 'Perlu scan QR — klik Hubungkan',
    FAILED: 'Sesi gagal — worker WA berhenti mengirim',
    STOPPED: 'Sesi berhenti — worker WA berhenti mengirim',
  }

  // ---- kelola sesi: tambah, hapus, hubungkan (scan QR) — semua lewat API Sender, WAHA tidak dibuka ke luar
  let adding = $state(false)
  let newName = $state('')
  let manageBusy = $state('') // nama sesi / '+' yang sedang diproses
  let manageMsg = $state(null)
  let qrFor = $state('') // sesi yang QR-nya sedang ditampilkan
  let qr = $state(null) // { mimetype, data }
  let qrErr = $state('')
  let qrTimer

  async function addSession(e) {
    e.preventDefault()
    manageBusy = '+'
    try {
      const name = newName.trim()
      await api('/api/ui/waha/sessions', { method: 'POST', body: { name } })
      manageMsg = { ok: true, msg: `Sesi ${name} dibuat` }
      newName = ''
      adding = false
      await load()
      connect(name, true)
    } catch (err) {
      manageMsg = { ok: false, msg: err.message }
    } finally {
      manageBusy = ''
    }
  }

  async function removeSession(name) {
    if (!(await confirmDialog({ title: 'Hapus sesi?', message: `Sesi "${name}" dihapus. Nomor WhatsApp yang tersambung akan keluar dan antrean sesi ini tidak terkirim.`, confirmText: 'Hapus sesi', danger: true }))) return
    manageBusy = name
    try {
      await api(`/api/ui/waha/sessions/${encodeURIComponent(name)}`, { method: 'DELETE' })
      if (qrFor === name) closeQR()
      if (openFor === name) openFor = ''
      manageMsg = { ok: true, msg: `Sesi ${name} dihapus` }
      await load()
    } catch (err) {
      manageMsg = { ok: false, msg: err.message }
    } finally {
      manageBusy = ''
    }
  }

  function closeQR() {
    clearInterval(qrTimer)
    qrFor = ''
    qr = null
    qrErr = ''
  }

  async function fetchQR() {
    try {
      qr = await api(`/api/ui/waha/sessions/${encodeURIComponent(qrFor)}/qr`)
      qrErr = ''
    } catch (err) {
      qr = null
      qrErr = err.message
    }
  }

  // Hubungkan: jalankan sesi bila belum jalan, lalu tampilkan QR dan segarkan tiap 5 dtk sampai tersambung.
  async function connect(name, started = false) {
    closeQR()
    qrFor = name
    manageBusy = name
    try {
      const s = info?.sessions?.find((x) => x.name === name)
      if (!started && s && (s.status === 'STOPPED' || s.status === 'FAILED')) {
        await api(`/api/ui/waha/sessions/${encodeURIComponent(name)}/start`, { method: 'POST' })
      }
    } catch (err) {
      qrErr = err.message
    } finally {
      manageBusy = ''
    }
    fetchQR()
    qrTimer = setInterval(async () => {
      await load()
      const s = info?.sessions?.find((x) => x.name === name)
      if (!s) return closeQR()
      if (s.status === 'WORKING') {
        manageMsg = { ok: true, msg: `Sesi ${name} tersambung${s.me ? ' sebagai ' + s.me : ''}` }
        return closeQR()
      }
      if (s.status === 'SCAN_QR_CODE') fetchQR()
    }, 5000)
  }
  onDestroy(() => clearInterval(qrTimer))
  // ---- tes kirim per sesi: langsung lewat WAHA, hasil tampil per sesi
  let openFor = $state('') // nama sesi yang form tesnya terbuka
  let phone = $state('')
  let text = $state('Tes pesan dari Sender. Abaikan jika tidak merasa meminta.')
  let busy = $state(false)
  let results = $state({}) // sesi -> { ok, msg }

  function toggle(name) {
    openFor = openFor === name ? '' : name
  }

  async function sendTest(e, session) {
    e.preventDefault()
    busy = true
    try {
      const r = await api(`/api/ui/waha/sessions/${encodeURIComponent(session)}/test`, { method: 'POST', body: { phone, text } })
      results[session] = { ok: true, msg: `Terkirim ke ${r.to} · ${new Date().toLocaleTimeString('id-ID')}`, id: r.provider_message_id }
    } catch (err) {
      results[session] = { ok: false, msg: err.message }
    } finally {
      busy = false
    }
  }

  // ---- batas harian WA (per sesi)
  let settings = $state(null)
  let limitInput = $state(500)
  let limitBusy = $state(false)
  let limitMsg = $state(null)

  async function loadSettings() {
    try {
      settings = await api('/api/ui/settings')
      if (!limitBusy && document.activeElement?.id !== 'wa-limit') limitInput = settings.wa_daily_limit
    } catch {}
  }
  onMount(() => {
    loadSettings()
    const t = setInterval(loadSettings, 10000)
    return () => clearInterval(t)
  })

  async function saveLimit(e) {
    e.preventDefault()
    limitBusy = true
    try {
      settings = await api('/api/ui/settings', { method: 'PUT', body: { wa_daily_limit: Number(limitInput) } })
      limitInput = settings.wa_daily_limit
      limitMsg = { ok: true, msg: 'Tersimpan' }
    } catch (err) {
      limitMsg = { ok: false, msg: err.message }
    } finally {
      limitBusy = false
    }
  }

  const dot = (ok) => (ok ? 'bg-emerald-500' : 'bg-red-500')
</script>

<section class="card mb-4 overflow-hidden">
  <div class="flex flex-wrap items-center justify-between gap-2 px-4 py-2">
    <div class="flex items-center gap-2.5">
      <span class="grid size-7 place-items-center rounded-lg bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"><Icon name="chat" size={16} /></span>
      <div>
        <h2 class="text-sm leading-tight font-semibold">WhatsApp · WAHA</h2>
        <p class="text-xs text-ink-3">
          {#if info?.reachable}{info.mock ? 'Mode mock (WAHA_URL kosong)' : `v${info.version} · ${info.engine}`}{:else}Status server{/if}
        </p>
      </div>
      {#if info}
        <span class="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset {info.reachable ? STYLE.WORKING : STYLE.FAILED}">
          <span class="size-1.5 rounded-full {dot(info.reachable)}"></span>{info.reachable ? 'Terhubung' : 'Tidak terjangkau'}
        </span>
      {/if}
    </div>
    {#if info && !info.mock && info.reachable}
      <button type="button" onclick={() => (adding = !adding)} aria-expanded={adding} class="btn py-1.5 text-xs {adding ? 'btn-primary' : 'btn-secondary'}"><Icon name="plus" size={12} />Tambah sesi</button>
    {/if}
  </div>

  {#if adding}
    <form onsubmit={addSession} class="flex flex-wrap items-end gap-3 border-t border-line bg-surface-2/40 px-4 py-3">
      <div>
        <label class="label" for="new-session">Nama sesi</label>
        <input id="new-session" class="input w-56" bind:value={newName} placeholder="mis. cs-1" maxlength="32" required />
      </div>
      <button disabled={manageBusy === '+'} class="btn btn-primary">{manageBusy === '+' ? 'Membuat…' : 'Buat & hubungkan'}</button>
      <p class="hint pb-2">Huruf, angka, - atau _ (maks 32). Setelah dibuat, scan QR dengan WhatsApp di ponsel.</p>
    </form>
  {/if}
  {#if manageMsg}
    <p class="border-t border-line px-4 py-1.5 text-sm {manageMsg.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-red-600 dark:text-red-400'}">{manageMsg.ok ? '✓' : '✕'} {manageMsg.msg}</p>
  {/if}

  {#if error}
    <p class="border-t border-line px-4 py-2 text-sm text-red-600 dark:text-red-400">{error}</p>
  {:else if info && !info.reachable}
    <p class="border-t border-line px-4 py-2 text-sm text-red-600 dark:text-red-400">Server WAHA tidak merespons: <span class="font-mono text-xs">{info.error}</span></p>
  {:else if info && info.sessions.length === 0}
    <p class="border-t border-line px-4 py-2 text-sm text-ink-2">Belum ada sesi. Klik <b>Tambah sesi</b>{#if info.session} (Sender memakai sesi <b>{info.session}</b>){/if}, lalu scan QR.</p>
  {:else if info}
    <div class="overflow-x-auto border-t border-line">
      <table class="w-full text-sm">
        <thead class="bg-surface-2/60"><tr><th class="th">Sesi</th><th class="th">Status</th><th class="th">Akun</th><th class="th">Grup</th><th class="th">Engine</th><th class="th"></th></tr></thead>
        <tbody class="divide-y divide-line">
          {#each info.sessions as s (s.name)}
            <tr>
              <td class="td font-medium">{s.name}{#if s.name === info.session}<span class="ml-2 rounded-md bg-brand-soft px-1.5 py-0.5 text-[10px] font-medium text-brand">dipakai Sender</span>{/if}</td>
              <td class="td">
                <span class="rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset {STYLE[s.status] ?? STYLE.STOPPED}">{s.status}</span>
                {#if HINT[s.status]}<span class="ml-2 text-xs text-ink-3">{HINT[s.status]}</span>{/if}
              </td>
              <td class="td text-ink-2">{s.me || '—'}</td>
              <td class="td whitespace-nowrap">
                {#if info.groups?.[s.name]}
                  {@const g = info.groups[s.name]}
                  <a href="#/groups?session={encodeURIComponent(s.name)}" class="font-medium tabular-nums hover:text-brand hover:underline"
                    title={g.error ? `Sync terakhir gagal: ${g.error}` : g.synced_at ? `Sync ${relTime(g.synced_at)}` : ''}>{g.count} grup</a>
                  {#if g.error}<span class="ml-1 text-xs text-red-600 dark:text-red-400" title={g.error}>· sync gagal</span>{/if}
                {:else}
                  <a href="#/groups?session={encodeURIComponent(s.name)}" class="text-xs text-ink-3 hover:text-brand">belum sync</a>
                {/if}
              </td>
              <td class="td text-ink-3">{s.engine || info.engine || '—'}{#if settings}<span class="ml-2 tabular-nums">· {settings.wa_sent_today?.[s.name] ?? 0}/{settings.wa_daily_limit} hari ini</span>{/if}</td>
              <td class="td text-right whitespace-nowrap">
                {#if !info.mock}
                  {#if s.status !== 'WORKING'}
                    <button type="button" onclick={() => connect(s.name)} disabled={manageBusy === s.name} aria-expanded={qrFor === s.name}
                      class="btn py-1 text-xs {qrFor === s.name ? 'btn-primary' : 'btn-secondary'}">Hubungkan</button>
                  {/if}
                  <button type="button" onclick={() => removeSession(s.name)} disabled={manageBusy === s.name} class="btn btn-danger py-1 text-xs">Hapus</button>
                {/if}
                <button type="button" onclick={() => toggle(s.name)} aria-expanded={openFor === s.name}
                  class="btn py-1 text-xs {openFor === s.name ? 'btn-primary' : 'btn-secondary'}"><Icon name="send" size={12} />Tes kirim</button>
              </td>
            </tr>
            {#if qrFor === s.name}
              <tr class="bg-surface-2/40">
                <td colspan="6" class="px-4 py-3">
                  <div class="flex flex-wrap items-center gap-4">
                    <div class="grid size-44 shrink-0 place-items-center rounded-lg border border-line bg-white p-1.5">
                      {#if qr}<img src="data:{qr.mimetype};base64,{qr.data}" alt="QR login WhatsApp untuk sesi {s.name}" class="size-full" />
                      {:else}<span class="px-2 text-center text-xs text-ink-3">{qrErr || 'Menunggu QR…'}</span>{/if}
                    </div>
                    <div class="max-w-md text-sm text-ink-2">
                      <p class="mb-1 font-medium text-ink">Hubungkan WhatsApp ke sesi {s.name}</p>
                      <ol class="list-decimal space-y-0.5 pl-5 text-xs">
                        <li>Buka WhatsApp di ponsel → <b>Perangkat tertaut</b></li>
                        <li>Ketuk <b>Tautkan perangkat</b>, lalu scan QR ini</li>
                        <li>Halaman ini otomatis berubah saat tersambung. QR diperbarui tiap beberapa detik.</li>
                      </ol>
                      <button type="button" onclick={closeQR} class="btn btn-ghost mt-2 px-2 py-1 text-xs">Tutup</button>
                    </div>
                  </div>
                </td>
              </tr>
            {/if}
            {#if openFor === s.name}
              <tr class="bg-surface-2/40">
                <td colspan="6" class="px-4 py-3">
                  <form onsubmit={(e) => sendTest(e, s.name)} class="grid gap-3 sm:grid-cols-[14rem_1fr_auto] sm:items-end">
                    <div>
                      <label class="label" for="tp-{s.name}">Nomor tujuan</label>
                      <input id="tp-{s.name}" class="input" bind:value={phone} placeholder="0812… atau +62812…" inputmode="tel" required />
                    </div>
                    <div>
                      <label class="label" for="tt-{s.name}">Pesan</label>
                      <input id="tt-{s.name}" class="input" bind:value={text} required />
                    </div>
                    <button disabled={busy || s.status !== 'WORKING'} class="btn btn-primary"><Icon name="send" size={14} />{busy ? 'Mengirim…' : `Kirim via ${s.name}`}</button>
                  </form>
                  {#if s.status !== 'WORKING'}
                    <p class="mt-2.5 text-xs text-amber-700 dark:text-amber-300">Sesi <b>{s.name}</b> berstatus {s.status} — tes hanya bisa dikirim saat WORKING.</p>
                  {:else}
                    <p class="hint mt-2.5">Dikirim langsung lewat sesi <b>{s.name}</b>, tanpa antrean. Batas 1 tes per 10 detik per sesi. Kirim hanya ke nomor yang bersedia menerima.</p>
                  {/if}
                  {#if results[s.name]}
                    <p class="mt-2 text-sm {results[s.name].ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-red-600 dark:text-red-400'}">
                      {results[s.name].ok ? '✓' : '✕'} {results[s.name].msg}
                    </p>
                  {/if}
                </td>
              </tr>
            {/if}
          {/each}
        </tbody>
      </table>
    </div>
  {:else}
    <p class="border-t border-line px-4 py-2 text-sm text-ink-3">Memuat…</p>
  {/if}

  {#if settings}
    <form onsubmit={saveLimit} class="flex flex-wrap items-end gap-3 border-t border-line px-4 py-3">
      <div>
        <label class="label" for="wa-limit">Batas kirim per hari <span class="hint">(per sesi)</span></label>
        <input id="wa-limit" type="number" min="1" max="100000" class="input w-40" bind:value={limitInput} required />
      </div>
      <button disabled={limitBusy || Number(limitInput) === settings.wa_daily_limit} class="btn btn-primary">{limitBusy ? 'Menyimpan…' : 'Simpan'}</button>
      {#if limitMsg}<p class="pb-2 text-sm {limitMsg.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-red-600 dark:text-red-400'}">{limitMsg.msg}</p>{/if}
    </form>
  {/if}
</section>
