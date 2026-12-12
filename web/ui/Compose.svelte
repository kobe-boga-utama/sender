<script>
  import { confirmDialog, promptDialog } from './dialog.svelte.js'
  import { onMount, untrack } from 'svelte'
  import { api, ApiError } from './api.js'
  import { varsOf, fmtSize } from './format.js'
  import Icon from './Icon.svelte'
  import SelectMenu from './SelectMenu.svelte'
  import BodyEditor from './BodyEditor.svelte'
  import MessagePreview from './MessagePreview.svelte'
  import Attachments from './Attachments.svelte'
  import DateTimePicker from './DateTimePicker.svelte'
  import { csvToLines } from './csv.js'

  // #/new?tpl=<id|nama>&group=<id grup>&session=<sesi WA>&mention=<nomor;nomor|all>&ctag=<tag,tag>&cmatch=any|all&cids=<id,id>
  let { tpl = '', group = '', session = '', mention = '', ctag = '', cmatch = '', cids = '' } = $props()

  // kanal & isi
  let wa = $state(true)
  let email = $state(true)
  let subject = $state('')
  let body = $state('')
  let format = $state('text')
  let waCustom = $state(false)
  let waBody = $state('')
  let tab = $state('email')

  // lampiran
  let attachments = $state([])
  let limits = $state(null)
  let attBlock = $state('')
  const readyFiles = $derived(attachments.filter((a) => a.status === 'done'))

  // template
  let templates = $state([])
  let templateId = $state('')
  let tplNote = $state('')

  // sesi WhatsApp pengirim ('' = sesi bawaan server)
  let waSession = $state('')
  let waSessions = $state([])
  let waDefault = $state('')
  let waLimit = $state(0)
  let waUsed = $state({})
  const sessionOptions = $derived([
    { value: '', label: `Bawaan server (${waDefault})` },
    ...waSessions
      .filter((s) => s.name !== waDefault)
      .map((s) => ({
        value: s.name,
        label: s.name + (s.status !== 'WORKING' ? ` (${s.status})` : ''),
        hint: s.me || undefined,
      })),
  ])
  const templateOptions = $derived([
    { value: '', label: 'Tanpa template: tulis sendiri' },
    ...(templates.length ? [{ divider: true }] : []),
    ...templates.map((t) => ({ value: t.id, label: t.name + (t.description ? `: ${t.description}` : '') })),
  ])
  const sessInfo = $derived(waSessions.find((s) => s.name === (waSession || waDefault)))

  onMount(async () => {
    try {
      const [o, st] = await Promise.all([api('/api/ui/waha'), api('/api/ui/settings')])
      waSessions = o.sessions ?? []
      waDefault = o.session
      waLimit = st.wa_daily_limit
      waUsed = st.wa_sent_today ?? {}
      if (session && waSessions.some((s) => s.name === session && s.name !== waDefault)) waSession = session
    } catch {}
    try {
      templates = (await api('/api/v1/templates')).items ?? []
    } catch {}
    if (tpl) useTemplate(tpl)
    try {
      contactTags = (await api('/api/v1/contacts/tags')).items ?? []
    } catch {}
  })

  // penerima dari buku kontak (tag dan/atau id terpilih dari halaman Kontak): kontaknya
  // dimasukkan ke kotak penerima sebagai baris biasa, supaya terlihat dan bisa diedit.
  let contactTags = $state([])
  // ctag/cmatch/cids/group/mention hanya dibaca sekali: App me-mount ulang Compose ({#key}) bila berubah
  const init = untrack(() => ({ ctag, cmatch, cids, group, mention }))
  let cTags = $state(init.ctag ? init.ctag.split(',').filter(Boolean) : [])
  let cMatch = $state(init.cmatch === 'all' ? 'all' : 'any')
  let cIds = $state(init.cids ? init.cids.split(',').filter(Boolean) : [])
  let contactLines = [] // baris yang terakhir dimasukkan dari kontak (diganti saat pilihan berubah)
  let cNote = $state(null) // { count, skipped, loading, error }
  let cSeq = 0
  const useContacts = $derived(cTags.length > 0 || cIds.length > 0)
  const clean = (v) =>
    String(v ?? '')
      .replace(/[\r\n,]+/g, ' ')
      .replace(/\s{2,}/g, ' ')
      .trim()

  async function fetchContacts(tags, match, ids) {
    const all = new Map()
    const pageAll = async (params) => {
      for (let offset = 0; ; offset += 500) {
        const r = await api(`/api/v1/contacts?${new URLSearchParams({ ...params, limit: 500, offset })}`)
        for (const c of r.items ?? []) all.set(c.id, c)
        if (!r.items?.length || offset + 500 >= r.total) break
      }
    }
    if (tags.length) await pageAll({ tag: tags.join(','), match })
    for (let i = 0; i < ids.length; i += 100) await pageAll({ ids: ids.slice(i, i + 100).join(',') })
    return [...all.values()]
  }

  // baris kotak penerima untuk satu kontak; alamat yang opt-out dibuang
  function contactLine(c) {
    const phone = c.opt_out?.wa ? '' : clean(c.phone)
    const mail = c.opt_out?.email ? '' : clean(c.email)
    if (!phone && !mail) return null
    const vars = Object.entries(c.vars ?? {})
      .map(([k, v]) => `${k}=${clean(v)}`)
      .filter((kv) => !kv.endsWith('='))
    return [clean(c.name), phone, mail, ...vars].join(', ').replace(/(, )+$/, '')
  }

  function putContactLines(lines) {
    const old = new Set(contactLines)
    const manual = recipientsText.split('\n').filter((l) => l.trim() && !old.has(l.trim()))
    const have = new Set(manual.map((l) => l.trim()))
    const fresh = [...new Set(lines)].filter((l) => !have.has(l))
    recipientsText = [...manual, ...fresh].join('\n')
    contactLines = fresh
  }

  $effect(() => {
    const tags = [...cTags]
    const m = cMatch
    const ids = [...cIds]
    const seq = ++cSeq
    if (!tags.length && !ids.length) {
      untrack(() => contactLines.length && putContactLines([]))
      cNote = null
      return
    }
    cNote = { ...untrack(() => cNote ?? {}), loading: true, error: '' }
    const t = setTimeout(async () => {
      try {
        const cs = await fetchContacts(tags, m, ids)
        if (seq !== cSeq) return
        const lines = cs.map(contactLine)
        putContactLines(lines.filter(Boolean))
        cNote = {
          count: contactLines.length,
          skipped: lines.filter((l) => !l).length,
          loading: false,
        }
      } catch (err) {
        if (seq === cSeq)
          cNote = {
            loading: false,
            error: err.message || 'Gagal membaca kontak',
          }
      }
    }, 200)
    return () => clearTimeout(t)
  })
  const toggleCTag = (t) => (cTags = cTags.includes(t) ? cTags.filter((x) => x !== t) : [...cTags, t])

  function useTemplate(id) {
    tplNote = ''
    templateId = ''
    if (!id) return
    const t = templates.find((x) => x.id === id || x.name === id)
    if (!t) {
      tplNote = `Template "${id}" tidak ditemukan`
      return
    }
    templateId = t.id
    ;({ subject, body, format } = t)
    waBody = t.wa_body
    waCustom = !!t.wa_body
  }

  const tplObj = $derived(templates.find((x) => x.id === templateId))
  const edited = $derived(
    !!tplObj &&
      (subject !== tplObj.subject ||
        body !== tplObj.body ||
        format !== tplObj.format ||
        (waCustom ? waBody : '') !== tplObj.wa_body),
  )

  async function saveAsTemplate() {
    const name = await promptDialog({
      title: 'Simpan sebagai template',
      label: 'Nama template baru',
      value: tplObj && edited ? `${tplObj.name}-2` : '',
      validate: (v) => (v ? '' : 'Nama wajib diisi'),
    })
    if (!name) return
    try {
      const t = await api('/api/v1/templates', {
        method: 'POST',
        body: { name, subject, body, format, wa_body: waCustom ? waBody : '' },
      })
      templates = [...templates, t].sort((a, b) => a.name.localeCompare(b.name))
      templateId = t.id
      tplNote = `Tersimpan sebagai template “${t.name}”`
    } catch (err) {
      error = err.message
      if (err instanceof ApiError && Array.isArray(err.details)) details = err.details
    }
  }

  // penerima: satu per baris "nama, nomor/id grup, email, var=nilai, mention=nomor;nomor|all"
  // dari halaman Grup WA (#/new?group=…): langsung terisi satu baris grup, kanal WA saja
  let recipientsText = $state(init.group ? `, ${init.group}, ` + (init.mention ? `, mention=${init.mention}` : '') : '')
  if (init.group) email = false
  const phoneOk = (p) => {
    const d = p.replace(/\D/g, '')
    return d.length >= 8 && d.length <= 15
  }
  // id grup sama seperti validate.NormalizeGroup: "120363…@g.us", atau tanpa akhiran bila jelas bukan nomor
  // (lebih dari 15 digit atau bentuk lama "628…-1600000000")
  const isGroup = (p) => /@g\.us$/i.test(p) || /^[0-9]{16,30}$/.test(p) || /^[0-9]{5,30}-[0-9]{5,20}$/.test(p)
  const groupOk = (p) => /^[0-9]{5,30}(-[0-9]{5,20})?(@g\.us)?$/i.test(p)
  // sama seperti validate.NormalizeMention: "@" di depan boleh; domain hanya c.us / s.whatsapp.net / lid
  const mentionOk = (m) => {
    const v = m.trim().toLowerCase().replace(/^@/, '')
    if (v === 'all' || /^[0-9]{5,30}@lid$/.test(v)) return true
    const at = v.indexOf('@')
    if (at >= 0 && !['c.us', 's.whatsapp.net'].includes(v.slice(at + 1))) return false
    return phoneOk(at >= 0 ? v.slice(0, at) : v)
  }
  const mailOk = (m) => /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(m)

  const parsed = $derived(
    recipientsText
      .split('\n')
      .map((l, i) => [l.trim(), i + 1])
      .filter(([l]) => l)
      .map(([l, line]) => {
        const [name = '', phone = '', mail = '', ...rest] = l.split(',').map((s) => s.trim())
        const vars = {}
        let mentions = []
        for (const kv of rest) {
          const i = kv.indexOf('=')
          if (i <= 0) continue
          const k = kv.slice(0, i).trim()
          const v = kv.slice(i + 1).trim()
          if (k === 'mention') mentions = v.split(/[;\s]+/).filter(Boolean)
          else vars[k] = v
        }
        const grp = isGroup(phone)
        const issues = []
        if (phone && grp && !groupOk(phone)) issues.push('id grup tidak valid')
        if (phone && !grp && !phoneOk(phone)) issues.push('nomor tidak valid')
        if (mail && !mailOk(mail)) issues.push('email tidak valid')
        if (!phone && !mail) issues.push('tanpa nomor & email')
        if (mentions.some((m) => !mentionOk(m))) issues.push('mention tidak valid')
        if (!grp && mentions.some((m) => m.toLowerCase() === 'all')) issues.push('mention=all hanya untuk grup')
        return {
          line,
          name,
          phone,
          group: grp,
          email: mail,
          vars,
          mentions,
          issues,
        }
      }),
  )
  const toRecipient = (r) => ({
    name: r.name,
    email: r.email,
    vars: r.vars,
    ...(r.group ? { group: r.phone } : { phone: r.phone }),
    ...(r.mentions.length ? { mentions: r.mentions } : {}),
  })
  const recipients = $derived(parsed.map(toRecipient))
  const usedVars = $derived(
    varsOf(email ? subject : '', body, wa && waCustom ? waBody : '').filter(
      (v) => v !== 'nama' && v !== 'name' && v !== 'mention',
    ),
  )
  const stats = $derived({
    wa: wa ? parsed.filter((r) => r.phone && (r.group ? groupOk(r.phone) : phoneOk(r.phone))).length : 0,
    email: email ? parsed.filter((r) => r.email && mailOk(r.email)).length : 0,
    invalid: parsed.filter((r) => r.issues.length).length,
    missingVars: usedVars.filter((v) => parsed.some((r) => !r.vars[v])),
  })
  const recipientVars = $derived([
    ...new Set([
      ...parsed.flatMap((r) => Object.keys(r.vars)),
      ...(parsed.some((r) => r.mentions.length) ? ['mention'] : []),
    ]),
  ])

  // impor CSV: isi file diubah ke format kotak penerima lalu ditambahkan ke kotak itu
  let csvInput = $state()
  let csvNote = $state(null) // { file, count, notes, prev } | { error }
  let dragging = $state(false)
  async function importCSV(file) {
    if (!file) return
    if (file.size > 20 << 20) {
      csvNote = { error: `${file.name} terlalu besar (maks 20 MB).` }
      return
    }
    const res = csvToLines(await file.text())
    if (res.error) {
      csvNote = { error: `${file.name}: ${res.error}` }
      return
    }
    const prev = recipientsText
    const base = prev.replace(/\s+$/, '')
    recipientsText = (base ? base + '\n' : '') + res.lines.join('\n')
    csvNote = {
      file: file.name,
      count: res.lines.length,
      notes: res.notes,
      prev,
      after: recipientsText,
      appended: !!base,
    }
  }
  function onCSVPicked(e) {
    importCSV(e.currentTarget.files?.[0])
    e.currentTarget.value = '' // file yang sama bisa dipilih lagi
  }
  function onDrop(e) {
    dragging = false
    const f = e.dataTransfer?.files?.[0]
    if (!f) return
    e.preventDefault()
    importCSV(f)
  }
  function undoCSV() {
    recipientsText = csvNote.prev
    csvNote = null
  }

  const SAMPLE =
    'Nama Penerima, 08xxxxxxxxxx, email@contoh.id, order=INV-001\nNama Kedua, +628xxxxxxxxxx, , order=INV-002\nNama Ketiga, , email2@contoh.id, order=INV-003'

  // jadwal
  let scheduled = $state(false)
  let schedule = $state('')

  // pratinjau per penerima (render server = sama dengan pengiriman)
  let pick = $state(0)
  let view = $state('wa')
  $effect(() => {
    view = tab
  })
  $effect(() => {
    if (pick >= parsed.length) pick = 0
  })
  const current = $derived(parsed[pick])

  let preview = $state(null)
  let previewing = $state(false)
  $effect(() => {
    const r = current
    const recipient = r
      ? toRecipient(r)
      : {
          name: 'Nama Penerima',
          vars: Object.fromEntries(usedVars.map((v) => [v, `[${v}]`])),
        }
    const req = {
      channels: [wa && 'wa', email && 'email'].filter(Boolean),
      subject,
      body,
      format,
      wa_body: waCustom ? waBody : '',
      wa_session: waSession || undefined,
      recipient,
    }
    previewing = true
    const t = setTimeout(async () => {
      try {
        preview = await api('/api/v1/preview', { method: 'POST', body: req })
      } catch {}
      previewing = false
    }, 250)
    return () => clearTimeout(t)
  })

  // kirim
  let busy = $state(false)
  let error = $state('')
  let details = $state([])
  const fieldErr = $derived(Object.fromEntries(details.filter((d) => d.index < 0).map((d) => [d.field, d.error])))
  const rowErr = $derived(details.filter((d) => d.index >= 0))

  const deliveries = $derived(stats.wa + stats.email)
  const canSend = $derived(
    (wa || email) && parsed.length > 0 && !cNote?.loading && (!scheduled || schedule) && !attBlock,
  )

  async function submit(e) {
    e.preventDefault()
    error = ''
    details = []
    const when = scheduled && schedule ? new Date(schedule) : null
    const what = when
      ? `dijadwalkan ${when.toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' })}`
      : 'dikirim sekarang'
    const att = readyFiles.length ? ` dengan ${readyFiles.length} lampiran` : ''
    const who = `${deliveries} pesan${att} ke ${parsed.length} penerima`
    if (
      !(await confirmDialog({
        title: 'Kirim broadcast?',
        message: `${who} akan ${what}.`,
        confirmText: when ? 'Jadwalkan' : 'Kirim sekarang',
      }))
    )
      return
    busy = true
    try {
      const r = await api('/api/v1/messages', {
        method: 'POST',
        body: {
          channels: [wa && 'wa', email && 'email'].filter(Boolean),
          recipients,
          template_id: templateId || undefined,
          wa_session: wa && waSession ? waSession : undefined,
          subject: email ? subject : '',
          body,
          format,
          wa_body: wa && waCustom ? waBody : '',
          scheduled_at: when ? when.toISOString() : null,
          attachments: readyFiles.map((a) => a.id),
        },
      })
      location.hash = `#/m/${r.message_id}`
    } catch (err) {
      error = err.message
      if (err instanceof ApiError && Array.isArray(err.details)) details = err.details
      if ((fieldErr.subject || fieldErr.body) && wa && email) tab = 'email'
    } finally {
      busy = false
    }
  }

  const step = () =>
    `grid size-6 shrink-0 place-items-center rounded-full border border-line-2 text-xs text-ink-2 tabular-nums`
</script>

<!-- header -->
<div class="mb-4 sm:mb-6">
  <h1 class="text-xl font-medium sm:text-2xl">Buat broadcast</h1>
  <p class="mt-1 text-sm text-ink-3">Satu pesan ke banyak penerima lewat WhatsApp, Email, atau keduanya.</p>
</div>

<form onsubmit={submit} class="grid items-start gap-4 sm:gap-5 xl:grid-cols-12">
  <div class="min-w-0 space-y-4 sm:space-y-5 xl:col-span-7">
    <!-- 1. kanal -->
    <section class="card p-4 sm:p-5">
      <h2 class="mb-3 flex items-center gap-2.5 text-sm font-medium">
        <span class={step(1)}>1</span>Kanal
      </h2>
      <div class="grid gap-3 min-[26rem]:grid-cols-2">
        {#each [['wa', 'chat', 'WhatsApp', 'Lewat sesi WAHA'], ['email', 'mail', 'Email', 'Lewat SMTP']] as [key, icon, label, sub]}
          {@const on = key === 'wa' ? wa : email}
          <button
            type="button"
            role="checkbox"
            aria-checked={on}
            onclick={() => (key === 'wa' ? (wa = !wa) : (email = !email))}
            class="flex items-center gap-3 rounded-md border p-3 text-left transition {on
              ? 'border-ink-3 bg-surface-2'
              : 'border-line hover:bg-surface-2'}"
          >
            <span
              class="grid size-9 place-items-center rounded-md {on
                ? 'bg-surface-3 text-ink'
                : 'bg-surface-2 text-ink-3'}"
            >
              <Icon name={icon} size={17} />
            </span>
            <span class="min-w-0 flex-1">
              <span class="block text-sm font-medium text-ink">
                {label}
              </span><span class="block text-xs text-ink-3">{sub}</span>
            </span>
            <span
              class="grid size-4.5 shrink-0 place-items-center rounded border {on
                ? 'border-ink bg-ink text-canvas'
                : 'border-line-2'}"
            >
              {#if on}<Icon name="check" size={11} />{/if}
            </span>
          </button>
        {/each}
      </div>
      {#if wa && waSessions.length > 0}
        <div class="mt-4">
          <label class="label" for="wa-session">Sesi WhatsApp pengirim</label>
          <SelectMenu
            id="wa-session"
            label="Sesi WhatsApp pengirim"
            options={sessionOptions}
            value={waSession}
            onchange={(v) => (waSession = v)}
          />
          {#if sessInfo && sessInfo.status !== 'WORKING'}
            <p class="mt-1.5 text-xs text-amber-300">
              Sesi {sessInfo.name} berstatus {sessInfo.status}; pesan menunggu di antrean sampai sesi WORKING.
            </p>
          {:else}
            {@const used = waUsed[waSession || waDefault] ?? 0}
            <p class="hint mt-1.5">
              Terkirim hari ini lewat sesi ini: {used} dari batas {waLimit}. Sisa antrean ditahan sampai besok.
            </p>
          {/if}
        </div>
      {/if}
      {#if !wa && !email}<p class="mt-2 text-xs text-red-300">Pilih minimal satu kanal.</p>{/if}
    </section>

    <!-- 2. isi -->
    <section class="card overflow-hidden">
      <div class="border-b border-line p-4 sm:p-5">
        <h2 class="mb-3 flex items-center gap-2.5 text-sm font-medium">
          <span class={step(2)}>2</span>Isi pesan
        </h2>
        <div class="flex flex-wrap gap-2">
          <div class="relative w-full min-w-0 sm:w-auto sm:min-w-56 sm:flex-1">
            <SelectMenu
              label="Template"
              icon="file"
              options={templateOptions}
              value={templateId}
              onchange={(v) => useTemplate(v)}
            />
          </div>
          <button
            type="button"
            onclick={saveAsTemplate}
            disabled={!body.trim()}
            class="btn btn-secondary w-full sm:w-auto"
            title="Simpan isi sekarang sebagai template baru"
          >
            Simpan sebagai template
          </button>
        </div>
        {#if tplObj}
          <p class="mt-2 flex flex-wrap items-center gap-2 text-xs">
            <span class="chip">Template · {tplObj.name}</span>
            {#if edited}<span class="text-amber-300"> Diubah: perubahan hanya berlaku untuk broadcast ini </span>{/if}
            <a href="#/templates/{tplObj.id}" class="link ml-auto"> Buka template </a>
          </p>
        {:else if tplNote}
          <p class="mt-2 text-xs text-ink-3">{tplNote}</p>
        {:else if !templates.length}
          <p class="mt-2 text-xs text-ink-3">
            Belum ada template · <a href="#/templates" class="act"> buat di menu Template </a>
          </p>
        {/if}
      </div>
      <BodyEditor
        bind:subject
        bind:body
        bind:format
        bind:waBody
        bind:waCustom
        bind:tab
        {wa}
        {email}
        {fieldErr}
        extraVars={recipientVars}
      />
      <Attachments bind:items={attachments} bind:limits bind:blocking={attBlock} {wa} {email} />
      {#if fieldErr.attachments}<p class="-mt-3 px-4 pb-4 text-xs text-red-300 sm:px-5">
          {fieldErr.attachments}
        </p>{/if}
    </section>

    <!-- 3. penerima -->
    <section class="card p-4 sm:p-5">
      <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
        <h2 class="flex items-center gap-2.5 text-sm font-medium">
          <span class={step(3)}>3</span>Penerima
        </h2>
        <div class="flex items-center gap-3">
          {#if !recipientsText}
            <button type="button" onclick={() => (recipientsText = SAMPLE)} class="act text-xs"> Isi contoh </button>
          {/if}
          <button type="button" onclick={() => csvInput.click()} class="btn btn-secondary text-xs">
            <Icon name="upload" size={13} />Impor CSV
          </button>
          <input
            bind:this={csvInput}
            type="file"
            accept=".csv,.tsv,.txt,text/csv,text/plain"
            class="hidden"
            onchange={onCSVPicked}
          />
        </div>
      </div>
      {#if contactTags.length || cIds.length}
        <div class="mb-4 rounded-md border border-line p-3">
          <div class="mb-2 flex flex-wrap items-center gap-2 text-xs">
            <span class="inline-flex items-center gap-1 font-medium text-ink-2">
              <Icon name="users" size={13} />Dari kontak
            </span>
            {#if cNote?.loading}<span class="chip"> Memuat… </span>{:else if useContacts && cNote && !cNote.error}<span
                class="chip tabular-nums"
              >
                {cNote.count} kontak
              </span>{/if}
            <a href="#/contacts" class="link ml-auto">Kelola kontak</a>
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            {#each contactTags as t (t.tag)}
              {@const on = cTags.includes(t.tag)}
              <button
                type="button"
                onclick={() => toggleCTag(t.tag)}
                aria-pressed={on}
                class="min-h-8 rounded-full px-3 text-xs font-medium ring-1 ring-inset transition pointer-coarse:min-h-11 {on
                  ? 'bg-ink text-canvas ring-ink'
                  : 'bg-white/5 text-ink-2 ring-line-2 hover:bg-surface-2'}"
              >
                {t.tag} <span class="tabular-nums opacity-70">{t.count}</span>
              </button>
            {/each}
            {#if cTags.length > 1}
              <div class="ml-1">
                <SelectMenu
                  label="Mode tag"
                  options={[
                    { value: 'any', label: 'salah satu tag' },
                    { value: 'all', label: 'semua tag' },
                  ]}
                  value={cMatch}
                  onchange={(v) => (cMatch = v)}
                />
              </div>
            {/if}
          </div>
          {#if cIds.length}
            <p class="mt-2 flex items-center gap-2 text-xs text-ink-2">
              {cIds.length} kontak dipilih dari halaman Kontak
              <button type="button" class="act" onclick={() => (cIds = [])}> Lepas pilihan </button>
            </p>
          {/if}
          {#if cNote?.error}<p class="mt-2 text-xs text-red-300" role="alert">
              {cNote.error}
            </p>{/if}
          <p class="hint mt-2">
            Kontak yang dipilih langsung masuk ke kotak penerima di bawah (nama, nomor, email, variabel) dan bisa
            diedit. Alamat yang opt-out tidak dimasukkan{#if cNote?.skipped}; {cNote.skipped} kontak dilewati karena semua
              alamatnya opt-out{/if}.
          </p>
        </div>
      {/if}
      <div
        role="group"
        aria-label="Kotak penerima, bisa menerima file CSV"
        class="relative overflow-hidden rounded-md border focus-within:border-focus {dragging
          ? 'border-ink ring-2 ring-white/15'
          : 'border-line'}"
        ondragover={(e) => {
          if (e.dataTransfer?.types?.includes('Files')) {
            e.preventDefault()
            dragging = true
          }
        }}
        ondragleave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget)) dragging = false
        }}
        ondrop={onDrop}
      >
        {#if dragging}
          <div
            class="pointer-events-none absolute inset-0 z-10 flex items-center justify-center bg-surface-2/90 text-sm font-medium text-ink"
          >
            Lepaskan file CSV untuk mengimpor penerima
          </div>
        {/if}
        <div
          class="flex items-center gap-3 overflow-x-auto border-b border-line bg-surface-2 px-3 py-1.5 font-mono text-[11px] whitespace-nowrap text-ink-3"
          aria-hidden="true"
        >
          <span>nama</span><span>·</span><span>nomor / id grup</span><span> · </span><span>email</span><span>
            ·
          </span><span>var=nilai …</span><span> · </span><span>mention=…</span>
        </div>
        <textarea
          bind:value={recipientsText}
          rows="7"
          aria-label="Daftar penerima"
          class="block w-full resize-y bg-surface px-3 py-2.5 font-mono text-[13px] leading-relaxed text-ink placeholder:text-ink-3 focus:outline-none pointer-coarse:text-base"
          placeholder={SAMPLE}></textarea>
      </div>
      {#if csvNote?.error}
        <p class="mt-2 flex items-start gap-2 rounded-md bg-red-400/10 px-3 py-2 text-xs text-red-300" role="alert">
          <span class="flex-1">{csvNote.error}</span>
          <button
            type="button"
            class="-my-1 grid size-8 place-items-center rounded-md opacity-80 hover:bg-white/5 hover:opacity-100"
            onclick={() => (csvNote = null)}
            aria-label="Tutup pesan"
          >
            <Icon name="x" size={14} />
          </button>
        </p>
      {:else if csvNote}
        <div class="mt-2 flex items-start gap-2 rounded-md bg-surface-2 px-3 py-2 text-xs" role="status">
          <div class="flex-1">
            <p class="font-medium text-ink">
              {csvNote.count} penerima dari
              <span class="font-mono">{csvNote.file}</span>
              {csvNote.appended ? 'ditambahkan di akhir kotak' : 'dimasukkan ke kotak'}. Periksa lalu edit bila perlu.
            </p>
            {#each csvNote.notes as n}<p class="text-ink-2">{n}</p>{/each}
          </div>
          {#if recipientsText === csvNote.after}<button type="button" class="act" onclick={undoCSV}>
              Batalkan
            </button>{/if}
          <button
            type="button"
            class="-my-1 grid size-8 place-items-center rounded-md text-ink-3 hover:bg-white/5 hover:text-ink"
            onclick={() => (csvNote = null)}
            aria-label="Tutup pesan"
          >
            <Icon name="x" size={14} />
          </button>
        </div>
      {/if}
      <p class="hint mt-1.5">
        Impor CSV (atau seret file ke kotak): header <span class="font-mono"> nama, nomor, email </span>, kolom lain
        menjadi variabel. Satu penerima per baris, kolom boleh kosong. Nomor lokal 08… otomatis menjadi 628…. Kirim ke
        grup WhatsApp dengan id grup (<span class="font-mono">120363…@g.us</span>, lihat
        <a href="#/groups" class="act">Grup WA</a>).
        <span class="font-mono">mention=0812…;0813…</span> menyebut anggota,
        <span class="font-mono">mention=all</span>
        semua anggota grup; posisinya bisa diatur dengan
        <span class="font-mono">{'{{mention}}'}</span>, bila tidak ditulis ditaruh di akhir pesan.
      </p>

      {#if parsed.length}
        <div class="mt-4 flex flex-wrap gap-2 text-xs">
          <span class="rounded bg-surface-2 px-2 py-1 font-medium text-ink tabular-nums">
            {parsed.length} penerima
          </span>
          {#if wa}<span
              class="inline-flex items-center gap-1 rounded bg-surface-2 px-2 py-1 font-medium text-ink-2 tabular-nums"
            >
              <Icon name="chat" size={11} />{stats.wa} WhatsApp
            </span>{/if}
          {#if email}<span
              class="inline-flex items-center gap-1 rounded bg-surface-2 px-2 py-1 font-medium text-ink-2 tabular-nums"
            >
              <Icon name="mail" size={11} />{stats.email} email
            </span>{/if}
          {#if stats.invalid}<span class="rounded bg-red-400/10 px-2 py-1 font-medium text-red-300 tabular-nums">
              {stats.invalid} perlu dicek
            </span>{/if}
        </div>
        {#if stats.missingVars.length}
          <p class="mt-2 text-xs text-amber-300">
            Sebagian penerima belum punya nilai untuk {stats.missingVars.map((v) => `{{${v}}}`).join(', ')}: bagian itu
            akan kosong.
          </p>
        {/if}

        <div class="mt-3 overflow-hidden rounded-md border border-line">
          <div class="max-h-64 overflow-auto">
            <table class="w-full text-xs">
              <thead class="sticky top-0 bg-surface-2">
                <tr class="text-left text-ink-3">
                  <th class="px-3 py-2 font-medium">#</th><th class="px-3 py-2 font-medium"> Nama </th><th
                    class="px-3 py-2 font-medium"
                  >
                    Nomor
                  </th><th class="px-3 py-2 font-medium"> Email </th><th class="px-3 py-2 font-medium">Variabel</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-line">
                {#each parsed as r, i (r.line)}
                  <tr
                    onclick={() => (pick = i)}
                    class="cursor-pointer transition {pick === i ? 'bg-surface-3' : 'hover:bg-surface-2'} {r.issues
                      .length
                      ? 'text-red-300'
                      : ''}"
                    title={r.issues.join(', ') || 'Klik untuk pratinjau'}
                  >
                    <td class="px-3 py-1.5 text-ink-3 tabular-nums">
                      {r.line}
                    </td>
                    <td class="max-w-32 truncate px-3 py-1.5 font-medium">
                      {r.name || '–'}
                    </td>
                    <td class="px-3 py-1.5 font-mono {wa ? '' : 'opacity-40'}">
                      {#if r.group}<span
                          class="mr-1 rounded bg-emerald-500/10 px-1 font-sans text-[10px] font-medium text-emerald-300"
                        >
                          grup
                        </span>{/if}{r.phone || '–'}
                    </td>
                    <td class="max-w-40 truncate px-3 py-1.5 {email ? '' : 'opacity-40'}">
                      {r.email || '–'}
                    </td>
                    <td class="max-w-40 truncate px-3 py-1.5 font-mono text-ink-3">
                      {[
                        ...Object.entries(r.vars).map(([k, v]) => `${k}=${v}`),
                        ...(r.mentions.length ? [r.mentions.map((m) => '@' + m.replace(/^@/, '')).join(' ')] : []),
                      ].join(' ') || '–'}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </div>
      {/if}
    </section>

    <!-- 4. jadwal -->
    <section class="card p-4 sm:p-5">
      <h2 class="mb-3 flex items-center gap-2.5 text-sm font-medium">
        <span class={step(4)}>4</span>Waktu kirim
      </h2>
      <div class="flex flex-wrap items-center gap-3">
        <div
          class="flex rounded-md border border-line bg-surface-2 p-0.5 text-sm font-medium"
          role="radiogroup"
          aria-label="Waktu kirim"
        >
          {#each [[false, 'send', 'Sekarang'], [true, 'clock', 'Jadwalkan']] as [v, icon, l]}
            <button
              type="button"
              role="radio"
              aria-checked={scheduled === v}
              onclick={() => (scheduled = v)}
              class="flex items-center gap-1.5 rounded px-3 py-1.5 transition {scheduled === v
                ? 'bg-surface-3 text-ink'
                : 'text-ink-3 hover:text-ink'}"
            >
              <Icon name={icon} size={14} />{l}
            </button>
          {/each}
        </div>
        {#if scheduled}
          <DateTimePicker bind:value={schedule} />
        {/if}
      </div>
    </section>
  </div>

  <!-- samping -->
  <aside class="min-w-0 space-y-4 xl:sticky xl:top-8 xl:col-span-5">
    <MessagePreview
      result={preview}
      bind:view
      {wa}
      {email}
      attachments={attachments.filter((a) => a.status !== 'error')}
      captionMax={limits?.wa_caption_max ?? 1024}
      linkOver={limits?.wa_file_as_link ? limits.wa_max_file_bytes : Infinity}
      linkBase={limits?.public_url}
      name={current?.name || (parsed.length ? '' : 'Nama Penerima')}
      to={current?.email}
      loading={previewing}
    >
      {#snippet header()}
        <div class="flex items-center gap-2 text-xs">
          {#if parsed.length}
            <span class="text-ink-3">Penerima</span>
            <button
              type="button"
              onclick={() => (pick = (pick - 1 + parsed.length) % parsed.length)}
              disabled={parsed.length < 2}
              class="btn btn-ghost size-8 p-0"
              aria-label="Penerima sebelumnya"
            >
              <Icon name="back" size={13} />
            </button>
            <span class="min-w-0 truncate font-medium">
              {current?.name || `Baris ${current?.line}`}
            </span>
            <button
              type="button"
              onclick={() => (pick = (pick + 1) % parsed.length)}
              disabled={parsed.length < 2}
              class="btn btn-ghost size-8 p-0"
              aria-label="Penerima berikutnya"
            >
              <Icon name="arrow" size={13} />
            </button>
            <span class="ml-auto text-ink-3 tabular-nums">
              {pick + 1} / {parsed.length}
            </span>
          {:else}
            <span class="text-ink-3"> Contoh data: tambahkan penerima untuk melihat isi sebenarnya </span>
          {/if}
        </div>
      {/snippet}
    </MessagePreview>

    <section class="card p-4 sm:p-5">
      <h2 class="mb-3 text-xs font-medium text-ink-3">Ringkasan</h2>
      <dl class="space-y-2 text-sm">
        <div class="flex justify-between gap-3">
          <dt class="text-ink-2">Kanal</dt>
          <dd class="font-medium">
            {[wa && 'WhatsApp', email && 'Email'].filter(Boolean).join(' + ') || '–'}
          </dd>
        </div>
        <div class="flex justify-between gap-3">
          <dt class="text-ink-2">Penerima</dt>
          <dd class="font-medium tabular-nums">{parsed.length}</dd>
        </div>
        <div class="flex justify-between gap-3">
          <dt class="text-ink-2">Pesan terkirim</dt>
          <dd class="font-medium tabular-nums">
            {deliveries}{#if wa && email}<span class="ml-1 font-normal text-ink-3">
                ({stats.wa} WA · {stats.email} email)
              </span>{/if}
          </dd>
        </div>
        <div class="flex justify-between gap-3">
          <dt class="text-ink-2">Waktu</dt>
          <dd class="font-medium">
            {scheduled
              ? schedule
                ? new Date(schedule).toLocaleString('id-ID', {
                    dateStyle: 'medium',
                    timeStyle: 'short',
                  })
                : 'belum dipilih'
              : 'Sekarang'}
          </dd>
        </div>
        {#if readyFiles.length}<div class="flex justify-between gap-3">
            <dt class="text-ink-2">Lampiran</dt>
            <dd class="font-medium tabular-nums">
              {readyFiles.length} file · {fmtSize(readyFiles.reduce((n, a) => n + a.size, 0))}
            </dd>
          </div>{/if}
        {#if tplObj}<div class="flex justify-between gap-3">
            <dt class="text-ink-2">Template</dt>
            <dd class="truncate font-mono text-xs">{tplObj.name}</dd>
          </div>{/if}
      </dl>

      {#if error}
        <div class="mt-4 rounded-md border border-red-400/30 bg-red-400/10 p-3 text-sm text-red-300" role="alert">
          <p class="font-medium">{error}</p>
          {#if rowErr.length}
            <ul class="mt-1.5 list-disc space-y-0.5 pl-5 text-xs">
              {#each rowErr.slice(0, 8) as d}<li>
                  Baris {parsed[d.index]?.line ?? d.index + 1}: {d.field}: {d.error}
                </li>{/each}
              {#if rowErr.length > 8}<li>
                  … dan {rowErr.length - 8} lainnya
                </li>{/if}
            </ul>
          {/if}
        </div>
      {/if}

      <button disabled={busy || !canSend} class="btn btn-primary mt-4 hidden min-h-11 w-full xl:inline-flex">
        <Icon name={scheduled ? 'clock' : 'send'} size={16} />{busy
          ? 'Memproses…'
          : scheduled
            ? 'Jadwalkan broadcast'
            : 'Kirim broadcast'}
      </button>
      {#if !parsed.length}<p class="mt-2 text-center text-xs text-ink-3">Tambahkan minimal satu penerima.</p>
      {:else if attBlock}<p class="mt-2 text-center text-xs text-amber-300">
          {attBlock}.
        </p>{/if}
    </section>
  </aside>

  <!-- ponsel & tablet: tombol kirim selalu dalam jangkauan jempol; ruangnya dicadangkan oleh spacer di bawah -->
  <div class="h-20 xl:hidden" aria-hidden="true"></div>
  <div
    class="fixed inset-x-0 bottom-0 z-20 border-t border-line bg-canvas/95 px-4 pt-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))] md:left-[var(--sidebar-w)] xl:hidden"
  >
    <div class="mx-auto flex max-w-[1200px] items-center gap-3">
      <p class="min-w-0 flex-1 truncate text-xs text-ink-3">
        <span class="font-medium text-ink tabular-nums">{deliveries}</span>
        pesan · {scheduled ? 'terjadwal' : 'kirim sekarang'}
      </p>
      <button disabled={busy || !canSend} class="btn btn-primary min-h-11 shrink-0 px-4">
        <Icon name={scheduled ? 'clock' : 'send'} size={16} />{busy ? 'Memproses…' : scheduled ? 'Jadwalkan' : 'Kirim'}
      </button>
    </div>
  </div>
</form>
