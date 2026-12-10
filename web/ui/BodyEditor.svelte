<script>
  // Editor isi pesan bersama (Template & Buat broadcast): tab Email / WhatsApp,
  // toolbar format, sisip variabel. Semua nilai two-way (bind:).
  import { promptDialog } from './dialog.svelte.js'
  import { tick } from 'svelte'
  import { api } from './api.js'
  import { varsOf } from './format.js'
  import Icon from './Icon.svelte'

  let {
    subject = $bindable(''),
    body = $bindable(''),
    format = $bindable('text'),
    waBody = $bindable(''),
    waCustom = $bindable(false),
    tab = $bindable('email'),
    wa = true, // kanal aktif
    email = true,
    fieldErr = {},
    extraVars = [], // variabel tambahan untuk chip (mis. dari data penerima)
  } = $props()

  const both = $derived(wa && email)
  const waOnly = $derived(wa && !email)
  // tab yang benar-benar tampil
  const shown = $derived(both ? tab : waOnly ? 'wa' : 'email')

  let els = $state({})
  let active = $state('body')

  const vars = $derived(varsOf(email ? subject : '', body, wa && waCustom ? waBody : ''))
  const chips = $derived([...new Set(['nama', ...vars, ...extraVars])])

  const get = (f) => (f === 'subject' ? subject : f === 'wa_body' ? waBody : body)
  const set = (f, v) => (f === 'subject' ? (subject = v) : f === 'wa_body' ? (waBody = v) : (body = v))

  async function edit(field, fn) {
    const el = els[field]
    if (!el) return
    const { selectionStart: a, selectionEnd: b } = el
    const value = get(field)
    const [text, ca, cb] = fn(value.slice(0, a), value.slice(a, b), value.slice(b))
    set(field, text)
    await tick()
    el.focus()
    el.setSelectionRange(ca, cb)
  }
  const insert = (s) => {
    const f = els[active] ? active : shown === 'wa' && waCustom && !waOnly ? 'wa_body' : 'body'
    return edit(f, (pre, _sel, post) => [pre + s + post, pre.length + s.length, pre.length + s.length])
  }
  const wrap = (field, open, close, fallback = 'teks') =>
    edit(field, (pre, sel, post) => {
      const inner = sel || fallback
      return [pre + open + inner + close + post, pre.length + open.length, pre.length + open.length + inner.length]
    })

  async function newVar() {
    const v = await promptDialog({
      title: 'Variabel baru', label: 'Nama variabel (huruf, angka, garis bawah)', confirmText: 'Sisipkan',
      validate: (v) => (/^\w+$/.test(v) ? '' : 'Hanya huruf, angka, dan _'),
    })
    if (!v) return
    insert(`{{${v}}}`)
  }

  const HTML_TOOLS = [
    ['B', 'Tebal', '<b>', '</b>', 'font-bold'],
    ['I', 'Miring', '<i>', '</i>', 'italic'],
    ['Link', 'Tautan', '<a href="https://">', '</a>', ''],
    ['• List', 'Daftar', '<ul>\n  <li>', '</li>\n</ul>', ''],
    ['¶', 'Paragraf', '<p>', '</p>', ''],
  ]
  const WA_TOOLS = [
    ['B', 'Tebal *teks*', '*', '*', 'font-bold'],
    ['I', 'Miring _teks_', '_', '_', 'italic'],
    ['S', 'Coret ~teks~', '~', '~', 'line-through'],
    ['</>', 'Monospace', '```', '```', 'font-mono'],
  ]

  // isi versi WA hasil konversi otomatis, dengan {{variabel}} tetap utuh
  async function autoWA() {
    const identity = Object.fromEntries(vars.map((v) => [v, `{{${v}}}`]))
    const r = await api('/api/v1/preview', {
      method: 'POST',
      body: { subject, body, format, channels: ['wa'], recipient: { name: '{{nama}}', vars: identity } },
    })
    return r.wa?.body ?? ''
  }

  // hanya WA + isi HTML (mis. dari template): ubah sekali jadi teks berformat WA
  async function htmlToWA() {
    try {
      body = await autoWA()
      format = 'text'
    } catch {}
  }

  // mode WA khusus, mulai dari hasil konversi otomatis
  async function customizeWA() {
    try {
      waBody = await autoWA()
    } catch {}
    waCustom = true
    tab = 'wa'
    await tick()
    els.wa_body?.focus()
  }

  const ta = 'block w-full resize-y bg-surface px-3 py-2.5 text-sm leading-relaxed text-ink placeholder:text-ink-3 focus:outline-none'
  const box = (err) => `overflow-hidden rounded-lg border focus-within:border-brand focus-within:ring-2 focus-within:ring-brand/20 ${err ? 'border-red-500' : 'border-line'}`
</script>

{#snippet toolbar(tools, field, right)}
  <div class="flex flex-wrap items-center gap-0.5 border-b border-line bg-surface-2/50 px-1.5 py-1">
    {#each tools as [l, title, o, c, cls]}
      <button type="button" {title} onclick={() => wrap(field, o, c)} class="cursor-pointer rounded px-2 py-1 text-xs text-ink-2 hover:bg-surface hover:text-ink {cls}">{l}</button>
    {/each}
    {#if right}<span class="ml-auto pr-1.5 text-[11px] text-ink-3">{right}</span>{/if}
  </div>
{/snippet}

{#snippet err(f)}
  {#if fieldErr[f]}<p class="mt-1 text-xs text-red-600 dark:text-red-400">{fieldErr[f]}</p>{/if}
{/snippet}

<div>
  {#if both}
    <div class="flex border-b border-line px-2" role="tablist">
      {#each [['email', 'mail', 'Email'], ['wa', 'chat', 'WhatsApp']] as [key, icon, label]}
        <button type="button" role="tab" aria-selected={tab === key} onclick={() => (tab = key)}
          class="relative -mb-px flex cursor-pointer items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition {tab === key ? 'border-brand text-ink' : 'border-transparent text-ink-3 hover:text-ink'}">
          <Icon name={icon} size={15} />{label}
          {#if key === 'wa'}
            <span class="rounded bg-surface-2 px-1.5 py-0.5 text-[10px] font-medium text-ink-3">{waCustom ? 'khusus' : 'otomatis'}</span>
          {:else if fieldErr.subject || fieldErr.body}
            <span class="size-1.5 rounded-full bg-red-500"></span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}

  <div class="space-y-4 p-5">
    {#if shown === 'email'}
      <div>
        <label class="label" for="be-subj">Subject</label>
        <input id="be-subj" bind:this={els.subject} onfocus={() => (active = 'subject')} bind:value={subject}
          class="input {fieldErr.subject ? 'border-red-500' : ''}" placeholder={'Pesanan {{order}} sedang dalam perjalanan'} />
        {@render err('subject')}
      </div>
      <div>
        <div class="mb-1.5 flex items-center justify-between gap-2">
          <span class="text-sm font-medium">Isi</span>
          <div class="flex rounded-lg border border-line bg-surface-2/60 p-0.5 text-xs font-medium" role="radiogroup" aria-label="Format email">
            {#each [['text', 'Teks'], ['html', 'HTML']] as [f, l]}
              <button type="button" role="radio" aria-checked={format === f} onclick={() => (format = f)}
                class="cursor-pointer rounded-md px-2.5 py-1 transition {format === f ? 'bg-surface text-ink shadow-sm' : 'text-ink-3 hover:text-ink'}">{l}</button>
            {/each}
          </div>
        </div>
        <div class={box(fieldErr.body)}>
          {#if format === 'html'}{@render toolbar(HTML_TOOLS, 'body')}{/if}
          <textarea bind:this={els.body} onfocus={() => (active = 'body')} bind:value={body} rows="11"
            class="{ta} {format === 'html' ? 'font-mono text-[13px]' : ''}" aria-label="Isi email"
            placeholder={format === 'html' ? '<p>Halo <b>{{nama}}</b>,</p>' : 'Halo {{nama}},'}></textarea>
        </div>
        {@render err('body')}
        <p class="hint mt-1.5">
          {format === 'html' ? 'Dikirim sebagai HTML beserta versi teks.' : 'Teks biasa.'} Tautan berhenti berlangganan ditambahkan otomatis.
        </p>
      </div>
    {:else if waOnly}
      <!-- hanya WhatsApp: isi utama ditulis langsung dengan format WA -->
      <div>
        <span class="mb-1.5 block text-sm font-medium">Isi pesan WhatsApp</span>
        <div class={box(fieldErr.body)}>
          {@render toolbar(WA_TOOLS, 'body', `${body.length} karakter`)}
          <textarea bind:this={els.body} onfocus={() => (active = 'body')} bind:value={body} rows="11" class={ta} aria-label="Isi WhatsApp"
            placeholder={'Halo *{{nama}}* 👋\n\nPesanan _{{order}}_ sudah dikirim.'}></textarea>
        </div>
        {@render err('body')}
        {#if format === 'html'}
          <div class="mt-2 flex flex-wrap items-center gap-2 rounded-lg bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
            Isi ini berformat HTML (untuk email). WhatsApp menerima versi teksnya: lihat pratinjau.
            <button type="button" onclick={htmlToWA} class="ml-auto cursor-pointer font-medium underline">Ubah jadi teks WA</button>
          </div>
        {/if}
      </div>
    {:else}
      <div class="grid gap-3 sm:grid-cols-2" role="radiogroup" aria-label="Sumber isi WhatsApp">
        {#each [[false, 'Otomatis dari email', format === 'html' ? 'HTML diubah ke format WA: tebal, miring, daftar, tautan.' : 'Memakai isi email apa adanya.'], [true, 'Tulis khusus WhatsApp', 'Lebih ringkas, dengan emoji dan format WA.']] as [val, title, desc]}
          <button type="button" role="radio" aria-checked={waCustom === val} onclick={() => (val && !waCustom ? customizeWA() : (waCustom = val))}
            class="flex cursor-pointer gap-3 rounded-lg border p-3 text-left transition {waCustom === val ? 'border-brand bg-brand-soft/60' : 'border-line hover:bg-surface-2'}">
            <span class="mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border {waCustom === val ? 'border-brand' : 'border-line'}">
              {#if waCustom === val}<span class="size-2 rounded-full bg-brand"></span>{/if}
            </span>
            <span><span class="block text-sm font-medium">{title}</span><span class="mt-0.5 block text-xs text-ink-3">{desc}</span></span>
          </button>
        {/each}
      </div>
      {#if waCustom}
        <div class={box(false)}>
          {@render toolbar(WA_TOOLS, 'wa_body', `${waBody.length} karakter`)}
          <textarea bind:this={els.wa_body} onfocus={() => (active = 'wa_body')} bind:value={waBody} rows="9" class={ta} aria-label="Isi khusus WhatsApp"
            placeholder={'Halo *{{nama}}* 👋\n\nPesanan _{{order}}_ sudah dikirim.'}></textarea>
        </div>
        <p class="hint">Email tetap memakai isi di tab Email.</p>
      {:else}
        <div class="rounded-lg bg-surface-2/60 px-3.5 py-3 text-sm text-ink-2">
          WhatsApp akan menerima versi dari isi email: lihat pratinjau di samping.
          <button type="button" onclick={customizeWA} class="mt-2 flex cursor-pointer items-center gap-1 text-xs font-medium text-brand hover:underline">
            <Icon name="pencil" size={12} />Sunting hasil otomatis sebagai isi WA khusus
          </button>
        </div>
      {/if}
    {/if}

    <div class="border-t border-line pt-4">
      <p class="mb-2 flex items-center gap-1.5 text-xs font-medium text-ink-3"><Icon name="braces" size={13} />Sisipkan variabel <span class="font-normal">· di posisi kursor</span></p>
      <div class="flex flex-wrap gap-1.5">
        {#each chips as v}
          <button type="button" onclick={() => insert(`{{${v}}}`)}
            class="cursor-pointer rounded-md border border-line bg-surface px-2 py-1 font-mono text-xs text-ink-2 transition hover:border-brand/50 hover:bg-brand-soft hover:text-brand">{`{{${v}}}`}</button>
        {/each}
        <button type="button" onclick={newVar} class="cursor-pointer rounded-md border border-dashed border-line px-2 py-1 text-xs text-ink-3 transition hover:border-brand/50 hover:text-brand">+ Variabel baru</button>
      </div>
      <p class="hint mt-2">Nilai diisi per penerima: <span class="font-mono">nama</span> dari nama penerima, sisanya dari <span class="font-mono">vars</span>.</p>
    </div>
  </div>
</div>
