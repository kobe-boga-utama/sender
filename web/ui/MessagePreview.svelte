<script>
  // Pratinjau bersama: gelembung chat WhatsApp & klien email. Isi dari POST /api/v1/preview.
  import { waHtml, emailDoc, fmtSize, fileExt } from './format.js'
  import Icon from './Icon.svelte'

  let {
    result = null,
    view = $bindable('wa'),
    wa = true,
    email = true,
    name = '',
    to = '', // alamat email penerima (opsional)
    loading = false,
    header, // snippet opsional di bawah judul (mis. pemilih penerima)
    attachments = [], // { name, size, mime, url? } — urutan sama dengan pengiriman
    captionMax = 1024,
    linkOver = Infinity, // file WA lebih besar dari ini dikirim sebagai link unduhan
    linkBase = '', // PUBLIC_URL (untuk contoh link)
  } = $props()

  // susunan bubble WA sama dengan pengiriman: teks menjadi caption file pertama bila muat
  // file di atas batas WA tidak dilampirkan, tapi ditulis sebagai link unduhan di teks (sama dengan server)
  const waFiles = $derived(attachments.filter((f) => f.size <= linkOver))
  const waLinks = $derived(attachments.filter((f) => f.size > linkOver))
  const waBubbles = $derived.by(() => {
    let text = result?.wa?.body?.trim() ?? ''
    if (waLinks.length) {
      const base = (linkBase || location.origin).replace(/\/+$/, '')
      const lt =
        '📎 *Unduh lampiran:*' +
        waLinks
          .map((f) => `\n${f.name} (${fmtSize(f.size).replace('.', ',')})\n${base}/files/${f.id || '…'}?exp=…`)
          .join('')
      text = text ? `${text}\n\n${lt}` : lt
    }
    if (!waFiles.length) return text ? [{ text }] : []
    const long = [...text].length > captionMax
    const out = long ? [{ text }] : []
    waFiles.forEach((f, i) => out.push({ file: f, caption: i === 0 && !long ? text : '' }))
    return out
  })
  const photo = (f) => (f.mime === 'image/jpeg' || f.mime === 'image/png') && f.size <= 16 << 20

  const both = $derived(wa && email)
  const shown = $derived(both ? view : wa ? 'wa' : 'email')
  const now = new Date().toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' })
</script>

<section class="card overflow-hidden">
  <div class="flex items-center justify-between border-b border-line px-4 py-2.5">
    <h2 class="text-xs font-medium text-ink-3">Pratinjau</h2>
    {#if both}
      <div
        class="flex rounded-md border border-line bg-surface-2 p-0.5 text-xs font-medium"
        role="tablist"
        aria-label="Pratinjau kanal"
      >
        {#each [['wa', 'chat', 'WhatsApp'], ['email', 'mail', 'Email']] as [k, icon, l]}
          <button
            type="button"
            role="tab"
            aria-selected={shown === k}
            onclick={() => (view = k)}
            class="flex items-center gap-1 rounded px-2.5 py-1 transition {shown === k
              ? 'bg-surface-3 text-ink'
              : 'text-ink-3 hover:text-ink'}"
          >
            <Icon name={icon} size={12} />{l}
          </button>
        {/each}
      </div>
    {/if}
  </div>
  {#if header}<div class="border-b border-line px-4 py-2.5">{@render header()}</div>{/if}

  <div class="p-4 transition-opacity {loading ? 'opacity-70' : ''}">
    {#if !wa && !email}
      <p class="py-16 text-center text-sm text-ink-3">Pilih minimal satu kanal</p>
    {:else if shown === 'wa'}
      <div class="overflow-hidden rounded-xl border border-line">
        <div class="flex items-center gap-2.5 border-b border-line bg-surface px-3 py-2">
          <span class="grid size-8 place-items-center rounded-full bg-surface-3 text-xs font-medium text-ink uppercase">
            {(name || '?')[0]}
          </span>
          <div class="min-w-0 leading-tight">
            <p class="truncate text-sm font-medium text-ink">{name || 'Penerima'}</p>
            <p class="text-[11px] text-ink-3">WhatsApp</p>
          </div>
        </div>
        <div class="flex min-h-72 flex-col justify-end bg-[#efeae2] p-3 dark:bg-[#0b141a]">
          {#each waBubbles as b, i}
            <div
              class="ml-auto w-fit max-w-[88%] rounded-lg bg-[#d9fdd3] text-[14px] leading-snug text-[#111b21] dark:bg-[#005c4b] dark:text-[#e9edef] {i
                ? 'mt-1'
                : ''} {i === waBubbles.length - 1 ? 'rounded-tr-sm' : ''} {b.file ? 'p-1' : 'px-2.5 pt-1.5 pb-1'}"
            >
              {#if b.file}
                {#if b.file.url && photo(b.file)}
                  <img
                    src={b.file.url}
                    alt={b.file.name}
                    class="block max-h-56 w-64 max-w-full rounded-md object-cover"
                  />
                {:else}
                  <div class="flex w-64 max-w-full items-center gap-2.5 rounded-md bg-black/5 p-2 dark:bg-white/5">
                    <span
                      class="grid h-10 w-8 shrink-0 place-items-center rounded bg-white text-[9px] font-bold text-[#667781] dark:bg-[#0b141a] dark:text-[#8696a0]"
                    >
                      {fileExt(b.file.name)}
                    </span>
                    <div class="min-w-0">
                      <p class="truncate text-[13px] font-medium">{b.file.name}</p>
                      <p class="text-[11px] text-[#667781] dark:text-[#8696a0]">
                        {fmtSize(b.file.size)} · {fileExt(b.file.name)}
                      </p>
                    </div>
                  </div>
                {/if}
                {#if b.caption}<div class="px-1.5 pt-1.5 break-words whitespace-pre-wrap">
                    {@html waHtml(b.caption)}
                  </div>{/if}
                <div
                  class="mt-0.5 flex items-center justify-end gap-1 px-1.5 text-[10px] text-[#667781] dark:text-[#8696a0]"
                >
                  {now}<span class="text-sky-500">✓✓</span>
                </div>
              {:else}
                <div class="break-words whitespace-pre-wrap">{@html waHtml(b.text)}</div>
                <div class="mt-0.5 flex items-center justify-end gap-1 text-[10px] text-[#667781] dark:text-[#8696a0]">
                  {now}<span class="text-sky-500">✓✓</span>
                </div>
              {/if}
            </div>
          {:else}
            <p class="m-auto text-xs text-[#667781]">Isi pesan masih kosong</p>
          {/each}
        </div>
      </div>
      {#if waLinks.length}
        <p class="mt-2 text-[11px] text-ink-3">
          {waLinks.length} file melebihi batas WhatsApp, jadi dikirim sebagai link unduhan di isi pesan.
        </p>
      {/if}
      {#if waFiles.length && waBubbles[0]?.text}
        <p class="mt-2 text-[11px] text-ink-3">
          Teks lebih dari {captionMax} karakter, jadi dikirim sebagai pesan terpisah sebelum file.
        </p>
      {/if}
    {:else}
      <div class="overflow-hidden rounded-xl border border-line bg-surface">
        <div class="border-b border-line px-4 py-3">
          <p class="text-[15px] leading-snug font-medium text-ink">{result?.email?.subject || '(tanpa subject)'}</p>
          <div class="mt-2 flex items-center gap-2 text-xs text-ink-3">
            <span class="grid size-6 place-items-center rounded-full bg-surface-3 text-[10px] font-medium text-ink">
              S
            </span>
            <span class="min-w-0 truncate">
              <span class="font-medium text-ink">Sender</span> · kepada {to || name || 'penerima'}
            </span>
            {#if result?.email?.format === 'html'}<span class="chip ml-auto">HTML</span>{/if}
          </div>
        </div>
        {#if result?.email?.format === 'html'}
          <iframe
            title="Pratinjau email"
            sandbox=""
            srcdoc={emailDoc(result.email.body)}
            class="block h-72 w-full bg-white"
          ></iframe>
        {:else}
          <div class="min-h-40 px-4 py-3.5 text-sm leading-relaxed break-words whitespace-pre-wrap">
            {result?.email?.body || ''}
          </div>
        {/if}
        {#if attachments.length}
          <div class="border-t border-line px-4 py-3">
            <p class="mb-2 flex items-center gap-1.5 text-[11px] font-medium text-ink-3">
              <Icon name="clip" size={12} />{attachments.length} lampiran
            </p>
            <div class="flex flex-wrap gap-2">
              {#each attachments as f}
                <span
                  class="inline-flex max-w-56 items-center gap-2 rounded-md border border-line bg-surface-2/50 px-2 py-1.5 text-xs"
                >
                  <span class="rounded bg-surface px-1 text-[9px] font-bold text-ink-2">{fileExt(f.name)}</span>
                  <span class="truncate">{f.name}</span><span class="shrink-0 text-ink-3">{fmtSize(f.size)}</span>
                </span>
              {/each}
            </div>
          </div>
        {/if}
        <div class="border-t border-line px-4 py-2 text-[11px] text-ink-3">
          <span class="underline">Berhenti berlangganan</span> · ditambahkan otomatis
        </div>
      </div>
      {#if result?.email?.text}
        <details class="mt-3 text-xs">
          <summary class="min-h-9 text-ink-3 hover:text-ink">Versi teks (untuk klien email tanpa HTML)</summary>
          <pre
            class="mt-2 max-h-48 overflow-auto rounded-lg bg-surface-2 p-3 font-sans whitespace-pre-wrap text-ink-2">{result
              .email.text}</pre>
        </details>
      {/if}
    {/if}
  </div>
</section>
