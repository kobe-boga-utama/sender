<script>
  // Lampiran broadcast: drag & drop / pilih file → diunggah langsung secara bertahap (progres,
  // bisa dibatalkan, otomatis lanjut bila koneksi putus) ke /api/v1/uploads; yang dikirim ke broadcast hanya id-nya.
  import { onMount } from 'svelte'
  import { api, uploadFile } from './api.js'
  import { fmtSize, fileExt, isImage } from './format.js'
  import Icon from './Icon.svelte'

  let {
    items = $bindable([]), // { key, id, name, size, mime, progress, status: uploading|done|error, error, url, note }
    limits = $bindable(null),
    blocking = $bindable(''), // alasan broadcast belum bisa dikirim ('' = aman)
    wa = true,
    email = true,
  } = $props()

  onMount(async () => {
    try {
      limits = await api('/api/v1/files/limits')
    } catch {}
  })

  let input
  let over = $state(false)
  const aborts = new Map()
  const sources = new Map() // key → File, untuk "Coba lagi" tanpa memilih ulang

  function add(list) {
    for (const file of list) {
      const key = crypto.randomUUID?.() ?? String(Math.random())
      const it = {
        key,
        id: '',
        name: file.name,
        size: file.size,
        mime: file.type,
        progress: 0,
        status: 'uploading',
        error: '',
        url: '',
        note: '',
      }
      if (isImage(file.type) && file.size < 20 << 20) it.url = URL.createObjectURL(file)
      if (limits && items.length >= limits.max_attachments) {
        it.status = 'error'
        it.error = `Maksimal ${limits.max_attachments} lampiran`
      } else if (limits && file.size > limits.max_file_bytes) {
        it.status = 'error'
        it.error = `Melebihi batas ${fmtSize(limits.max_file_bytes)} per file`
      } else if (!file.size) {
        it.status = 'error'
        it.error = 'File kosong'
      }
      items = [...items, it]
      if (it.status === 'uploading') {
        sources.set(key, file)
        start(key, file)
      }
    }
  }

  function patch(key, p) {
    items = items.map((x) => (x.key === key ? { ...x, ...p } : x))
  }

  async function start(key, file) {
    const up = uploadFile(
      file,
      (p) => patch(key, { progress: p }),
      (note) => patch(key, { note }),
    )
    aborts.set(key, up.abort)
    try {
      const f = await up.promise
      patch(key, {
        id: f.id,
        mime: f.mime,
        size: f.size,
        name: f.name,
        status: 'done',
        progress: 1,
        note: '',
      })
      sources.delete(key)
    } catch (err) {
      if (err.message !== 'dibatalkan') patch(key, { status: 'error', error: err.message, note: '' })
    } finally {
      aborts.delete(key)
    }
  }

  function retry(it) {
    patch(it.key, { status: 'uploading', error: '', progress: 0 })
    start(it.key, sources.get(it.key))
  }

  function remove(it) {
    aborts.get(it.key)?.()
    sources.delete(it.key)
    if (it.url) URL.revokeObjectURL(it.url)
    items = items.filter((x) => x.key !== it.key)
    // file belum dipakai broadcast: hapus dari server (bila gagal, dibersihkan otomatis nanti)
    if (it.id) api(`/api/v1/files/${it.id}`, { method: 'DELETE' }).catch(() => {})
  }

  function move(i, d) {
    const j = i + d
    if (j < 0 || j >= items.length) return
    const a = [...items]
    ;[a[i], a[j]] = [a[j], a[i]]
    items = a
  }

  const total = $derived(items.filter((x) => x.status !== 'error').reduce((n, x) => n + x.size, 0))
  const waPhoto = (it) => (it.mime === 'image/jpeg' || it.mime === 'image/png') && it.size <= 16 << 20
  const waOver = (it) => wa && limits && it.size > limits.wa_max_file_bytes
  const waLink = (it) => waOver(it) && limits.wa_file_as_link // dikirim sebagai link unduhan
  const waTooBig = (it) => waOver(it) && !limits.wa_file_as_link // ditolak
  // file pertama yang benar-benar dilampirkan ke WA (bukan link) membawa teks sebagai caption
  const captionKey = $derived(items.find((x) => x.status === 'done' && !waOver(x))?.key)
  const anyLink = $derived(items.some((x) => x.status === 'done' && waLink(x)))
  const emailOver = $derived(email && limits && total > limits.email_max_total_bytes)

  $effect(() => {
    blocking = items.some((x) => x.status === 'uploading')
      ? items.some((x) => x.note)
        ? 'Menunggu koneksi untuk melanjutkan unggahan'
        : 'Tunggu unggahan selesai'
      : items.some((x) => x.status === 'error')
        ? 'Hapus lampiran yang gagal'
        : items.some(waTooBig)
          ? 'Ada lampiran melebihi batas WhatsApp'
          : emailOver
            ? 'Total lampiran melebihi batas email'
            : ''
  })
</script>

<div class="border-t border-line p-4 sm:p-5">
  <div class="mb-3 flex items-center justify-between gap-2">
    <h3 class="flex items-center gap-2 text-sm font-medium">
      <Icon name="clip" size={15} />Lampiran
      <span class="font-normal text-ink-3">(opsional)</span>
    </h3>
    {#if items.length}<span class="text-xs text-ink-3 tabular-nums">
        {items.length} file · {fmtSize(total)}
      </span>{/if}
  </div>

  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    ondragover={(e) => {
      e.preventDefault()
      over = true
    }}
    ondragleave={() => (over = false)}
    ondrop={(e) => {
      e.preventDefault()
      over = false
      add(e.dataTransfer.files)
    }}
    class="rounded-md border border-dashed transition {over ? 'border-ink bg-surface-2' : 'border-line-2'}"
  >
    {#if items.length}
      <ul class="divide-y divide-line">
        {#each items as it, i (it.key)}
          <li class="flex items-center gap-3 px-3 py-2.5">
            {#if it.url}
              <img src={it.url} alt="" class="size-10 shrink-0 rounded-md border border-line object-cover" />
            {:else}
              <span
                class="grid size-10 shrink-0 place-items-center rounded-md bg-surface-2 text-[10px] font-semibold text-ink-2"
              >
                {fileExt(it.name)}
              </span>
            {/if}
            <div class="min-w-0 flex-1">
              <p class="truncate text-sm font-medium text-ink" title={it.name}>
                {it.name}
              </p>
              {#if it.status === 'uploading'}
                <div class="mt-1.5 flex items-center gap-2">
                  <div class="h-1.5 flex-1 overflow-hidden rounded-full bg-surface-2">
                    <div
                      class="h-full rounded-full transition-[width] {it.note ? 'bg-amber-400' : 'bg-ink-2'}"
                      style="width:{Math.round(it.progress * 100)}%"
                    ></div>
                  </div>
                  <span class="text-[11px] text-ink-3 tabular-nums">
                    {Math.round(it.progress * 100)}% · {fmtSize(it.size)}
                  </span>
                </div>
                {#if it.note}
                  <p class="mt-1 flex items-center gap-1 text-[11px] text-amber-300">
                    <Icon name="alert" size={12} />{it.note}
                    <span class="text-ink-3"> Progres tersimpan, tidak mulai dari awal. </span>
                  </p>
                {/if}
              {:else if it.status === 'error'}
                <p class="text-xs text-red-300">
                  {it.error}
                  {#if sources.has(it.key)}<button type="button" onclick={() => retry(it)} class="act ml-1">
                      Coba lagi
                    </button>{/if}
                </p>
              {:else}
                <p class="flex flex-wrap items-center gap-x-2 text-xs text-ink-3">
                  <span class="tabular-nums">{fmtSize(it.size)}</span>
                  {#if wa && !waOver(it)}<span>
                      · WA: {waPhoto(it) ? 'foto' : 'dokumen'}
                    </span>{/if}
                  {#if waLink(it)}<span
                      class="text-amber-300"
                      title="Melebihi batas file WhatsApp {fmtSize(limits.wa_max_file_bytes)}"
                    >
                      · WA: dikirim sebagai link unduhan
                    </span>{/if}
                  {#if waTooBig(it)}<span class="text-red-300">
                      · melebihi batas WhatsApp {fmtSize(limits.wa_max_file_bytes)}
                    </span>{/if}
                  {#if wa && it.key === captionKey}<span> · membawa teks pesan </span>{/if}
                </p>
              {/if}
            </div>
            {#if items.length > 1 && it.status === 'done'}
              <div class="flex flex-col">
                <button
                  type="button"
                  onclick={() => move(i, -1)}
                  disabled={i === 0}
                  class="grid h-6 w-8 place-items-center rounded text-ink-3 hover:bg-surface-2 hover:text-ink disabled:opacity-30 pointer-coarse:h-11"
                  aria-label="Naikkan urutan {it.name}"
                >
                  <span class="rotate-180">
                    <Icon name="chevron" size={14} />
                  </span>
                </button>
                <button
                  type="button"
                  onclick={() => move(i, 1)}
                  disabled={i === items.length - 1}
                  class="grid h-6 w-8 place-items-center rounded text-ink-3 hover:bg-surface-2 hover:text-ink disabled:opacity-30 pointer-coarse:h-11"
                  aria-label="Turunkan urutan {it.name}"
                >
                  <Icon name="chevron" size={14} />
                </button>
              </div>
            {/if}
            <button
              type="button"
              onclick={() => remove(it)}
              class="btn btn-ghost size-9 p-0"
              aria-label={it.status === 'uploading' ? 'Batalkan unggahan' : 'Hapus lampiran'}
              title={it.status === 'uploading' ? 'Batalkan' : 'Hapus'}
            >
              <Icon name="x" size={15} />
            </button>
          </li>
        {/each}
      </ul>
    {/if}
    <button
      type="button"
      onclick={() => input.click()}
      class="flex min-h-11 w-full items-center justify-center gap-2 px-3 text-sm text-ink-2 transition hover:text-ink {items.length
        ? 'border-t border-dashed border-line-2 py-2.5'
        : 'py-6'}"
    >
      <Icon name="upload" size={16} />
      {#if items.length}Tambah file{:else}<span>
          <span class="font-medium text-ink underline underline-offset-2"> Pilih file </span>
          <span class="max-sm:hidden">atau tarik ke sini</span>
        </span>{/if}
    </button>
    <input
      bind:this={input}
      type="file"
      multiple
      class="hidden"
      onchange={(e) => {
        add(e.currentTarget.files)
        e.currentTarget.value = ''
      }}
    />
  </div>

  {#if emailOver}
    <p class="mt-2 flex items-start gap-1.5 text-xs text-red-300">
      <Icon name="alert" size={13} />
      Total {fmtSize(total)} melebihi batas email {fmtSize(limits.email_max_total_bytes)}. Kirim lewat WhatsApp saja,
      kurangi file, atau bagikan file besar sebagai link di isi pesan.
    </p>
  {/if}
  {#if anyLink && limits.public_url_local}
    <p class="mt-2 flex items-start gap-1.5 text-xs text-amber-300">
      <Icon name="alert" size={13} />
      <span>
        Link unduhan memakai PUBLIC_URL <code class="font-mono break-all">
          {limits.public_url}
        </code>, alamat lokal yang tidak bisa dibuka penerima. Set PUBLIC_URL ke alamat publik server ini.
      </span>
    </p>
  {/if}
  {#if limits}
    <p class="hint mt-2">
      Maks {fmtSize(limits.max_file_bytes)} per file{#if wa}
        · WhatsApp {fmtSize(limits.wa_max_file_bytes)}/file{/if}{#if email}
        · email total {fmtSize(limits.email_max_total_bytes)}{/if}.
      {#if wa}Di WhatsApp, foto JPG/PNG tampil sebagai gambar; file lain dikirim sebagai dokumen{#if limits.wa_file_as_link};
          file di atas {fmtSize(limits.wa_max_file_bytes)} dikirim sebagai link unduhan (berlaku {limits.file_link_days} hari){/if}.{/if}
    </p>
  {/if}
</div>
