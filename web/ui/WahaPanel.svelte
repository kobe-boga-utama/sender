<script>
  import { confirmDialog } from './dialog.svelte.js'
  import { onMount, onDestroy } from 'svelte'
  import { api } from './api.js'
  import Icon from './Icon.svelte'
  import Modal from './Modal.svelte'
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
    WORKING: 'bg-emerald-400/10 text-emerald-300 ring-emerald-400/20',
    SCAN_QR_CODE: 'bg-amber-400/10 text-amber-300 ring-amber-400/20',
    STARTING: 'bg-cyan-400/10 text-cyan-300 ring-cyan-400/20',
    STOPPED: 'bg-white/5 text-ink-2 ring-white/10',
    FAILED: 'bg-red-400/10 text-red-300 ring-red-400/20',
  }
  const HINT = {
    SCAN_QR_CODE: 'Perlu scan QR. Ketuk Hubungkan.',
    FAILED: 'Sesi gagal, worker WA berhenti mengirim.',
    STOPPED: 'Sesi berhenti, worker WA berhenti mengirim.',
  }

  // kelola sesi: tambah, hapus, hubungkan (scan QR) — semua lewat API Sender, WAHA tidak dibuka ke luar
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
    if (
      !(await confirmDialog({
        title: 'Hapus sesi?',
        message: `Sesi "${name}" dihapus. Nomor WhatsApp yang tersambung akan keluar dan antrean sesi ini tidak terkirim.`,
        confirmText: 'Hapus sesi',
        danger: true,
      }))
    )
      return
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
  // tes kirim per sesi: langsung lewat WAHA, hasil tampil per sesi
  let openFor = $state('') // nama sesi yang form tesnya terbuka
  let phone = $state('')
  let text = $state('Tes pesan dari Sender. Abaikan jika tidak merasa meminta.')
  let busy = $state(false)
  let results = $state({}) // sesi -> { ok, msg }

  const testSession = $derived(info?.sessions?.find((x) => x.name === openFor))

  async function sendTest(e, session) {
    e.preventDefault()
    busy = true
    try {
      const r = await api(`/api/ui/waha/sessions/${encodeURIComponent(session)}/test`, {
        method: 'POST',
        body: { phone, text },
      })
      results[session] = {
        ok: true,
        msg: `Terkirim ke ${r.to} · ${new Date().toLocaleTimeString('id-ID')}`,
        id: r.provider_message_id,
      }
    } catch (err) {
      results[session] = { ok: false, msg: err.message }
    } finally {
      busy = false
    }
  }

  // batas harian WA (per sesi)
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

  const dot = (ok) => (ok ? 'bg-emerald-400' : 'bg-red-400')
</script>

<!-- dirender di dalam grid Layanan: baris pengaturan WA (lebar penuh) lalu satu card per sesi -->
<div class="col-span-full flex flex-wrap items-center gap-x-3 gap-y-2">
  <h2 class="text-sm font-medium">WhatsApp · WAHA</h2>
  <span class="text-xs text-ink-3">
    {#if info?.reachable}{info.mock ? 'Mode mock (WAHA_URL kosong)' : `v${info.version} · ${info.engine}`}{:else}Status
      server{/if}
  </span>
  {#if info}
    <span
      class="inline-flex items-center gap-1.5 rounded px-2 py-0.5 text-xs font-medium ring-1 ring-inset {info.reachable
        ? STYLE.WORKING
        : STYLE.FAILED}"
    >
      <span class="size-1.5 rounded-full {dot(info.reachable)}"></span>{info.reachable
        ? 'Terhubung'
        : 'Tidak terjangkau'}
    </span>
  {/if}
  <div class="flex w-full flex-wrap items-center gap-2 sm:ml-auto sm:w-auto">
    {#if settings}
      <form onsubmit={saveLimit} class="flex flex-wrap items-center gap-2">
        <label class="w-full text-xs text-ink-2 sm:w-auto" for="wa-limit">Batas kirim/hari per sesi</label>
        <input
          id="wa-limit"
          type="number"
          inputmode="numeric"
          min="1"
          max="100000"
          class="input w-24 py-1 text-sm"
          bind:value={limitInput}
          required
        />
        <button
          disabled={limitBusy || Number(limitInput) === settings.wa_daily_limit}
          class="btn btn-secondary text-xs"
        >
          {limitBusy ? 'Menyimpan…' : 'Simpan'}
        </button>
        {#if limitMsg}<span class="text-xs {limitMsg.ok ? 'text-emerald-300' : 'text-red-300'}" role="status">
            {limitMsg.msg}
          </span>{/if}
      </form>
    {/if}
    {#if info && !info.mock && info.reachable}
      <button
        type="button"
        onclick={() => (adding = !adding)}
        aria-expanded={adding}
        aria-controls="add-session"
        class="btn btn-secondary text-xs {adding ? 'border-ink-3 text-ink' : ''}"
      >
        <Icon name="plus" size={13} />Tambah sesi
      </button>
    {/if}
  </div>
</div>

{#if adding}
  <form id="add-session" onsubmit={addSession} class="card col-span-full flex flex-wrap items-end gap-3 p-4">
    <div class="w-full sm:w-56">
      <label class="label" for="new-session">Nama sesi</label>
      <input id="new-session" class="input" bind:value={newName} placeholder="mis. cs-1" maxlength="32" required />
    </div>
    <button disabled={manageBusy === '+'} class="btn btn-primary">
      {manageBusy === '+' ? 'Membuat…' : 'Buat dan hubungkan'}
    </button>
    <p class="hint pb-2">Huruf, angka, - atau _ (maks 32). Setelah dibuat, scan QR dengan WhatsApp di ponsel.</p>
  </form>
{/if}
{#if manageMsg}
  <p class="col-span-full text-sm {manageMsg.ok ? 'text-emerald-300' : 'text-red-300'}" role="status">
    {manageMsg.ok ? '' : 'Gagal: '}{manageMsg.msg}
  </p>
{/if}

{#if error}
  <section class="card p-4 text-sm text-red-300" role="alert">
    Status WAHA gagal dimuat: {error}. Dicoba lagi tiap 10 detik.
  </section>
{:else if info && !info.reachable}
  <section class="card p-4 text-sm text-red-300">
    Server WAHA tidak merespons: <span class="font-mono text-xs break-all">{info.error}</span>
  </section>
{:else if info && info.sessions.length === 0}
  <section class="card p-4 text-sm text-ink-2">
    Belum ada sesi WhatsApp. Klik <b>Tambah sesi</b>{#if info.session}
      (Sender memakai sesi <b>{info.session}</b>){/if}, lalu scan QR.
  </section>
{:else if info}
  {#each info.sessions as s (s.name)}
    {@const g = info.groups?.[s.name]}
    <article class="card flex flex-col p-4">
      <div class="flex items-start gap-2.5">
        <span class="grid size-9 shrink-0 place-items-center rounded-md bg-surface-3 text-ink-2">
          <Icon name="chat" size={17} />
        </span>
        <div class="min-w-0 flex-1">
          <h3 class="flex items-center gap-1.5 font-medium">
            <span class="truncate">{s.name}</span>
            {#if s.name === info.session}<span class="chip shrink-0">bawaan</span>{/if}
          </h3>
          <p class="truncate text-xs text-ink-3">{s.me || 'Belum tertaut ke nomor'}</p>
        </div>
        <span
          class="shrink-0 rounded px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset {STYLE[s.status] ??
            STYLE.STOPPED}"
        >
          {s.status}
        </span>
      </div>
      {#if HINT[s.status]}<p class="mt-2 text-xs text-amber-300">{HINT[s.status]}</p>{/if}

      <div class="mt-3 grid grid-cols-3 gap-2">
        <a
          href="#/groups?session={encodeURIComponent(s.name)}"
          class="rounded-md bg-surface-2 px-2.5 py-2 transition hover:bg-surface-3"
          title={g?.error
            ? `Sync terakhir gagal: ${g.error}`
            : g?.synced_at
              ? `Sync ${relTime(g.synced_at)}`
              : 'Belum sync'}
        >
          <span class="block text-[11px] text-ink-3">Grup</span>
          <span class="block text-base font-semibold tabular-nums {g?.error ? 'text-red-300' : ''}">
            {g ? g.count - (g.communities ?? 0) : '–'}
          </span>
        </a>
        <a
          href="#/groups?session={encodeURIComponent(s.name)}"
          class="rounded-md bg-surface-2 px-2.5 py-2 transition hover:bg-surface-3"
        >
          <span class="block text-[11px] text-ink-3">Komunitas</span>
          <span class="block text-base font-semibold tabular-nums">{g ? (g.communities ?? 0) : '–'}</span>
        </a>
        <div class="rounded-md bg-surface-2 px-2.5 py-2">
          <span class="block text-[11px] text-ink-3">Hari ini</span>
          <span class="block text-base font-semibold tabular-nums">
            {settings ? (settings.wa_sent_today?.[s.name] ?? 0) : '–'}<span class="text-xs font-normal text-ink-3">
              {settings ? `/${settings.wa_daily_limit}` : ''}
            </span>
          </span>
        </div>
      </div>
      <p class="mt-2 truncate text-[11px] text-ink-3">
        Engine {s.engine || info.engine || '–'} ·
        {#if g?.error}<span class="text-red-300" title={g.error}>sync grup gagal</span>{:else if g?.synced_at}sync grup {relTime(
            g.synced_at,
          )}{:else}grup belum sync{/if}
      </p>

      <div class="mt-auto flex flex-wrap gap-2 pt-3">
        <button
          type="button"
          onclick={() => (openFor = s.name)}
          aria-haspopup="dialog"
          class="btn btn-secondary text-xs"
        >
          <Icon name="send" size={13} />Tes kirim
        </button>
        {#if !info.mock}
          {#if s.status !== 'WORKING'}
            <button
              type="button"
              onclick={() => connect(s.name)}
              disabled={manageBusy === s.name}
              aria-expanded={qrFor === s.name}
              class="btn btn-secondary text-xs {qrFor === s.name ? 'border-ink-3 text-ink' : ''}"
            >
              Hubungkan
            </button>
          {/if}
          <button
            type="button"
            onclick={() => removeSession(s.name)}
            disabled={manageBusy === s.name}
            class="btn btn-danger ml-auto text-xs"
          >
            Hapus
          </button>
        {/if}
      </div>

      {#if qrFor === s.name}
        <div class="mt-3 rounded-md bg-surface-2 p-3 text-sm text-ink-2">
          <div class="mx-auto grid size-48 place-items-center rounded-md bg-white p-1.5">
            {#if qr}<img
                src="data:{qr.mimetype};base64,{qr.data}"
                alt="QR login WhatsApp untuk sesi {s.name}"
                class="size-full"
              />
            {:else}<span class="px-2 text-center text-xs text-neutral-700">{qrErr || 'Menunggu QR…'}</span>{/if}
          </div>
          <ol class="mt-3 list-decimal space-y-0.5 pl-5 text-xs">
            <li>Buka WhatsApp di ponsel, lalu <b>Perangkat tertaut</b></li>
            <li>Ketuk <b>Tautkan perangkat</b>, lalu scan QR ini</li>
            <li>Otomatis berubah saat tersambung; QR diperbarui tiap beberapa detik.</li>
          </ol>
          <button type="button" onclick={closeQR} class="btn btn-ghost mt-2 text-xs">Tutup QR</button>
        </div>
      {/if}
    </article>
  {/each}
{:else}
  <section class="card p-4 text-sm text-ink-3" role="status">Memuat sesi WhatsApp…</section>
{/if}

{#if testSession}
  <Modal
    open
    onclose={() => (openFor = '')}
    title="Tes kirim WhatsApp"
    subtitle="Sesi {testSession.name}{testSession.me ? ' · ' + testSession.me : ''} · {testSession.status}"
  >
    <form onsubmit={(e) => sendTest(e, testSession.name)} class="grid gap-3">
      <div>
        <label class="label text-xs" for="tp-{testSession.name}">Nomor tujuan</label>
        <input
          id="tp-{testSession.name}"
          class="input"
          bind:value={phone}
          placeholder="0812… atau +62812…"
          inputmode="tel"
          required
        />
      </div>
      <div>
        <label class="label text-xs" for="tt-{testSession.name}">Pesan</label>
        <textarea id="tt-{testSession.name}" class="input" rows="3" bind:value={text} required></textarea>
      </div>
      <button disabled={busy || testSession.status !== 'WORKING'} class="btn btn-primary">
        <Icon name="send" size={14} />{busy ? 'Mengirim…' : `Kirim via ${testSession.name}`}
      </button>
      {#if testSession.status !== 'WORKING'}
        <p class="text-xs text-amber-300">Sesi berstatus {testSession.status}. Tes hanya bisa dikirim saat WORKING.</p>
      {:else}
        <p class="hint">
          Langsung lewat sesi ini, tanpa antrean. Maks 1 tes per 10 detik. Kirim hanya ke nomor yang bersedia menerima.
        </p>
      {/if}
      {#if results[testSession.name]}
        <p class="text-sm {results[testSession.name].ok ? 'text-emerald-300' : 'text-red-300'}" role="status">
          {results[testSession.name].ok ? 'Berhasil.' : 'Gagal:'}
          {results[testSession.name].msg}
        </p>
      {/if}
    </form>
  </Modal>
{/if}
