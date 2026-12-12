<script>
  // Halaman depan publik (sebelum login). Tombol Masuk → #/login.
  import { onMount } from 'svelte'
  import Icon from './Icon.svelte'

  const year = new Date().getFullYear()
  const REPO = 'kobe-boga-utama/sender'
  const GH = `https://github.com/${REPO}`
  const RELEASES = `${GH}/releases/latest`
  let stars = $state(null) // jumlah star GitHub; null = belum/gagal dimuat
  let tag = $state('') // versi rilis terbaru, mis. v1.0.0
  let menuOpen = $state(false)

  // info repo publik dari GitHub API; di-cache 10 menit agar tidak kena rate limit (60/jam per IP)
  async function loadRepo() {
    const KEY = 'sender-gh'
    try {
      const c = JSON.parse(sessionStorage.getItem(KEY) || 'null')
      if (c && Date.now() - c.at < 600e3) return ((stars = c.stars), (tag = c.tag))
    } catch {}
    const get = (u) =>
      fetch(`https://api.github.com/repos/${REPO}${u}`, { headers: { Accept: 'application/vnd.github+json' } })
        .then((r) => (r.ok ? r.json() : null))
        .catch(() => null)
    const [repo, rel] = await Promise.all([get(''), get('/releases/latest')])
    stars = repo?.stargazers_count ?? null
    tag = rel?.tag_name ?? ''
    if (repo) sessionStorage.setItem(KEY, JSON.stringify({ at: Date.now(), stars, tag }))
  }
  const fmtStars = (n) => (n >= 1000 ? `${(n / 1000).toFixed(1).replace('.0', '')}k` : String(n))

  onMount(loadRepo)

  // navigasi di halaman tanpa mengubah hash (hash dipakai router)
  function go(id) {
    menuOpen = false
    const el = document.getElementById(id)
    el?.scrollIntoView({
      behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth',
      block: 'start',
    })
    el?.focus({ preventScroll: true })
  }
  const SECTIONS = [
    ['fitur', 'Fitur'],
    ['alur', 'Alur kerja'],
    ['api', 'API'],
    ['unduh', 'Pasang'],
  ]

  const features = [
    {
      cat: 'WhatsApp',
      items: [
        [
          'Multi sesi WAHA',
          'Beberapa nomor sekaligus, masing-masing dengan QR login, batas kirim harian, dan jeda acak antar pesan.',
        ],
        [
          'Grup dan komunitas',
          'Grup tersinkron otomatis per sesi. Komunitas dipisah dari grup, lengkap dengan anggota dan grup pengumuman.',
        ],
        [
          'Mention anggota',
          'Sebut anggota grup dengan @ dari editor. Pratinjau menampilkan hasil akhirnya sebelum dikirim.',
        ],
      ],
    },
    {
      cat: 'Email',
      items: [
        ['SMTP sendiri', 'Gmail, Outlook, atau server sendiri lewat SSL/TLS atau STARTTLS. Koneksi diuji berkala.'],
        ['Bounce dan opt-out', 'Alamat yang memantul atau berhenti berlangganan tidak dikirimi lagi.'],
      ],
    },
    {
      cat: 'Konten',
      items: [
        [
          'Template dan variabel',
          'Template HTML dan teks dengan {{variabel}} per penerima, pratinjau untuk WhatsApp dan Email.',
        ],
        ['Lampiran besar', 'Dokumen, gambar, atau video diunggah bertahap dan bisa dilanjutkan bila koneksi putus.'],
      ],
    },
    {
      cat: 'Antrean',
      items: [
        [
          'Retry dan backoff',
          'Gagal sementara dicoba ulang dengan jeda bertambah. Gagal permanen bisa dikirim ulang dengan satu klik.',
        ],
        [
          'Jadwal dan pembatalan',
          'Atur waktu kirim, pantau antrean per kanal, dan batalkan broadcast yang belum terkirim.',
        ],
      ],
    },
    {
      cat: 'Penerima',
      items: [
        ['Kontak dan tag', 'Impor CSV, kelompokkan dengan tag, lalu kirim ke satu tag tanpa menyalin nomor.'],
        ['Audit', 'Setiap perubahan dari dashboard dan API tercatat lengkap dengan pelaku dan alamat IP.'],
      ],
    },
  ]

  const flow = [
    ['API atau dashboard', 'Aplikasi atau admin membuat broadcast.'],
    ['Validasi', 'Nomor, email, dan daftar opt-out diperiksa.'],
    ['Antrean', 'Pesan diantrekan per kanal, sesuai jadwal.'],
    ['Worker', 'Dikirim dengan jeda, batas laju, dan batas harian.'],
    ['WAHA dan SMTP', 'Pesan keluar lewat WhatsApp atau Email.'],
    ['Status dan riwayat', 'Terkirim, dicoba ulang, atau gagal, per penerima.'],
  ]

  const endpoints = [
    ['POST', '/api/v1/messages', 'Buat broadcast'],
    ['GET', '/api/v1/messages/{id}/deliveries', 'Status per penerima'],
    ['POST', '/api/v1/messages/{id}/retry-failed', 'Kirim ulang yang gagal'],
    ['POST', '/api/v1/contacts/import', 'Impor kontak dari CSV'],
    ['GET', '/api/v1/wa/groups', 'Daftar grup WhatsApp'],
  ]
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && (menuOpen = false)} />

<div class="min-h-dvh overflow-x-clip bg-canvas text-ink-2">
  <a
    href="#isi"
    onclick={(e) => (e.preventDefault(), go('isi'))}
    class="sr-only z-50 rounded-md bg-ink px-3 py-2 text-sm text-canvas focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
  >
    Lewati ke konten
  </a>

  <header class="sticky top-0 z-30 border-b border-line bg-canvas/95">
    <div class="mx-auto flex h-14 max-w-[1200px] items-center gap-4 px-4 sm:px-6">
      <a
        href="#/"
        onclick={(e) => (e.preventDefault(), scrollTo({ top: 0 }))}
        class="flex min-h-11 items-center gap-2 text-[15px] font-medium text-ink"
      >
        <span class="text-brand"><Icon name="send" size={17} /></span>Sender
      </a>
      <nav class="hidden items-center md:flex" aria-label="Bagian halaman">
        {#each SECTIONS as [id, label]}
          <button
            type="button"
            onclick={() => go(id)}
            class="rounded-md px-3 py-2 text-[13px] text-ink-2 transition hover:text-ink hover:underline hover:underline-offset-4"
          >
            {label}
          </button>
        {/each}
        <a
          href="/docs/"
          class="rounded-md px-3 py-2 text-[13px] text-ink-2 transition hover:text-ink hover:underline hover:underline-offset-4"
        >
          Dokumentasi
        </a>
      </nav>
      <div class="ml-auto flex items-center gap-2">
        <a
          href={GH}
          target="_blank"
          rel="noopener"
          class="hidden min-h-9 items-center gap-1.5 rounded-md border border-line px-3 text-[13px] text-ink-2 transition hover:border-line-2 hover:text-ink sm:inline-flex"
        >
          <Icon name="github" size={15} />GitHub{#if stars !== null}<span class="text-ink-3 tabular-nums">
              {fmtStars(stars)}
            </span>{/if}<span class="sr-only">(tab baru)</span>
        </a>
        <a
          href="#/login"
          class="inline-flex min-h-9 items-center rounded-full bg-ink px-4 text-[13px] font-medium text-canvas transition hover:bg-ink-2 pointer-coarse:min-h-11"
        >
          Masuk
        </a>
        <button
          type="button"
          onclick={() => (menuOpen = !menuOpen)}
          aria-expanded={menuOpen}
          aria-controls="landing-menu"
          class="inline-flex min-h-11 items-center gap-2 rounded-md px-3 text-[13px] text-ink transition hover:bg-surface-2 md:hidden"
        >
          <Icon name={menuOpen ? 'x' : 'menu'} size={17} />Menu
        </button>
      </div>
    </div>
    {#if menuOpen}
      <nav id="landing-menu" class="border-t border-line px-2 pb-3 md:hidden" aria-label="Bagian halaman">
        {#each SECTIONS as [id, label]}
          <button
            type="button"
            onclick={() => go(id)}
            class="flex min-h-11 w-full items-center rounded-md px-3 text-left text-[15px] text-ink-2 hover:bg-surface-2 hover:text-ink"
          >
            {label}
          </button>
        {/each}
        <a
          href="/docs/"
          class="flex min-h-11 items-center rounded-md px-3 text-[15px] text-ink-2 hover:bg-surface-2 hover:text-ink"
        >
          Dokumentasi API
        </a>
        <a
          href={GH}
          target="_blank"
          rel="noopener"
          class="flex min-h-11 items-center gap-2 rounded-md px-3 text-[15px] text-ink-2 hover:bg-surface-2 hover:text-ink"
        >
          GitHub{#if stars !== null}<span class="text-ink-3 tabular-nums">· {fmtStars(stars)} star</span>{/if}<span
            class="sr-only"
          >
            (tab baru)
          </span>
        </a>
      </nav>
    {/if}
  </header>

  <main id="isi" tabindex="-1" class="outline-none">
    <!-- Hero: judul kiri, permintaan API sungguhan di kanan sebagai cuplikan produk -->
    <section class="relative">
      <div class="hero-floor pointer-events-none absolute inset-x-0 bottom-0 h-2/5" aria-hidden="true"></div>
      <div
        class="relative mx-auto grid max-w-[1200px] gap-10 px-4 pt-12 pb-14 sm:px-6 sm:pt-16 lg:grid-cols-[1.1fr_1fr] lg:items-end lg:gap-12 lg:pt-24 lg:pb-24"
      >
        <div>
          <h1 class="display text-[2.5rem] text-ink sm:text-5xl lg:text-[4rem]">
            Broadcast WhatsApp dan Email dari satu antrean.
          </h1>
          <p class="mt-5 max-w-xl text-base leading-relaxed text-ink-3 sm:text-[17px]">
            Sender menerima pesan dari dashboard atau satu panggilan API, lalu mengurus antrean, jeda kirim, retry,
            template, dan riwayat status tiap penerima. Dipasang di server Anda sendiri.
          </p>
          <div class="mt-8 flex flex-col gap-3 sm:flex-row">
            <a
              href="#/login"
              class="inline-flex min-h-11 items-center justify-center rounded-md bg-brand px-4 text-sm font-medium text-brand-ink transition hover:bg-brand-hover"
            >
              Masuk ke dashboard
            </a>
            <a
              href={RELEASES}
              target="_blank"
              rel="noopener"
              class="inline-flex min-h-11 items-center justify-center gap-2 rounded-md border border-line-2 px-4 text-sm text-ink-2 transition hover:border-ink-3 hover:text-ink"
            >
              <Icon name="download" size={15} />Unduh {tag || 'rilis terbaru'}<span class="sr-only">(tab baru)</span>
            </a>
          </div>
          <p class="mt-6 flex flex-wrap gap-x-3 gap-y-1 text-[13px] text-ink-3">
            <span>Open source, Apache-2.0</span><span aria-hidden="true">·</span>
            <span>Satu binary, data di SQLite</span><span aria-hidden="true">·</span>
            <a href="/docs/" class="underline decoration-line-2 underline-offset-4 hover:text-ink">API Docs</a>
          </p>
        </div>

        <figure class="frame min-w-0 rounded-xl bg-surface">
          <figcaption class="flex items-center justify-between gap-3 border-b border-line px-4 py-3 text-xs">
            <span class="mono text-ink-2"><span class="text-brand">POST</span> /api/v1/messages</span>
            <span class="text-ink-3">contoh permintaan</span>
          </figcaption>
          <pre class="overflow-x-auto p-4 font-mono text-[12.5px] leading-relaxed text-ink-2 sm:p-5"><span
              class="text-ink-3">curl</span
            > -X POST https://sender.anda/api/v1/messages \
  -H <span class="text-ink">"X-Api-Key: sk_…"</span> \
  -d <span class="text-ink"
              >'{'{'}
  "channels": ["wa", "email"],
  "subject": "Tagihan {'{{nomor}}'}",
  "body": "Halo {'{{nama}}'}, tagihan Anda…",
  "recipients": [{'{'}
    "name": "Nama Penerima",
    "phone": "08xx…",
    "email": "email@contoh.id",
    "vars": {'{'} "nomor": "INV-0042" {'}'}
  {'}'}]
{'}'}'</span
            ></pre>
          <div class="border-t border-line px-4 py-3 font-mono text-[12.5px] text-ink-3 sm:px-5">
            <span class="text-emerald-300">202 Accepted</span>
            {'{'} "status": "processing", "deliveries": {'{'} "wa": 1, "email": 1 {'}'}
            {'}'}
          </div>
        </figure>
      </div>
    </section>

    <!-- Fitur: daftar per kategori, kategori di kiri, isi di kanan -->
    <section id="fitur" tabindex="-1" class="scroll-mt-16 border-t border-line outline-none">
      <div class="mx-auto max-w-[1200px] px-4 py-14 sm:px-6 lg:py-24">
        <h2 class="heading max-w-2xl text-[1.75rem] sm:text-[2rem] lg:text-5xl">
          Yang diurus Sender supaya aplikasi Anda tidak perlu.
        </h2>
        <div class="mt-10 lg:mt-14">
          {#each features as g}
            <div
              class="grid gap-x-12 gap-y-4 border-t border-line py-6 md:grid-cols-[10rem_1fr] lg:grid-cols-[14rem_1fr]"
            >
              <h3 class="text-sm font-medium text-ink">{g.cat}</h3>
              <dl class="grid gap-x-10 gap-y-5 sm:grid-cols-2">
                {#each g.items as [t, d]}
                  <div>
                    <dt class="text-[15px] font-medium text-ink">{t}</dt>
                    <dd class="mt-1 text-sm leading-relaxed text-ink-3">{d}</dd>
                  </div>
                {/each}
              </dl>
            </div>
          {/each}
        </div>
      </div>
    </section>

    <!-- Alur kerja: urutan nyata dari permintaan sampai status -->
    <section id="alur" tabindex="-1" class="scroll-mt-16 border-t border-line bg-surface outline-none">
      <div class="mx-auto max-w-[1200px] px-4 py-14 sm:px-6 lg:py-24">
        <h2 class="heading text-[1.75rem] sm:text-[2rem]">Jalur setiap pesan</h2>
        <p class="mt-3 max-w-xl text-sm leading-relaxed text-ink-3 sm:text-[15px]">
          Setiap penerima punya status sendiri, jadi Anda tahu persis siapa yang sudah menerima dan siapa yang perlu
          dikirim ulang.
        </p>
        <ol class="mt-10 grid border-l border-line sm:grid-cols-2 sm:border-t sm:border-l-0 lg:grid-cols-6">
          {#each flow as [t, d], i}
            <li class="relative py-4 pl-6 sm:py-5 sm:pr-4 sm:pl-0 lg:pr-5">
              <span
                class="absolute top-[1.4rem] -left-[3px] size-1.5 rounded-full bg-ink-3 sm:top-0 sm:left-0 sm:-translate-y-1/2"
                aria-hidden="true"
              ></span>
              <span class="mono text-xs text-ink-3">{String(i + 1).padStart(2, '0')}</span>
              <p class="mt-1 text-[15px] font-medium text-ink">{t}</p>
              <p class="mt-1 text-[13px] leading-relaxed text-ink-3">{d}</p>
            </li>
          {/each}
        </ol>
      </div>
    </section>

    <!-- API: teks kiri, daftar endpoint kanan -->
    <section id="api" tabindex="-1" class="scroll-mt-16 border-t border-line outline-none">
      <div class="mx-auto grid max-w-[1200px] gap-10 px-4 py-14 sm:px-6 lg:grid-cols-2 lg:gap-16 lg:py-24">
        <div>
          <h2 class="heading text-[1.75rem] sm:text-[2rem]">Satu endpoint untuk dua kanal</h2>
          <p class="mt-4 max-w-lg text-sm leading-relaxed text-ink-3 sm:text-[15px]">
            Aplikasi internal cukup mengirim satu request dengan API key masing-masing. Validasi, antrean, retry, dan
            callback status ke URL Anda ditangani Sender.
          </p>
          <a
            href="/docs/"
            class="mt-6 inline-flex min-h-11 items-center gap-2 rounded-md border border-line-2 px-4 text-sm text-ink-2 transition hover:border-ink-3 hover:text-ink"
          >
            Buka dokumentasi OpenAPI
          </a>
        </div>
        <ul class="min-w-0 divide-y divide-line rounded-xl border border-line bg-surface">
          {#each endpoints as [m, path, label]}
            <li class="flex flex-col gap-1 px-4 py-3 sm:flex-row sm:items-center sm:gap-4">
              <span class="mono min-w-0 flex-1 truncate text-[13px] text-ink-2">
                <span class="inline-block w-11 text-ink-3">{m}</span>{path}
              </span>
              <span class="text-[13px] text-ink-3">{label}</span>
            </li>
          {/each}
        </ul>
      </div>
    </section>

    <!-- Pasang sendiri -->
    <section id="unduh" tabindex="-1" class="scroll-mt-16 border-t border-line bg-surface outline-none">
      <div class="mx-auto grid max-w-[1200px] gap-10 px-4 py-14 sm:px-6 lg:grid-cols-2 lg:gap-16 lg:py-24">
        <div>
          <h2 class="heading text-[1.75rem] sm:text-[2rem]">Pasang di server sendiri</h2>
          <p class="mt-4 max-w-lg text-sm leading-relaxed text-ink-3 sm:text-[15px]">
            Satu binary untuk Linux, macOS, dan Windows, atau jalankan lengkap dengan WAHA lewat Docker Compose.
          </p>
          <div class="mt-6 flex flex-col gap-3 sm:flex-row">
            <a
              href={RELEASES}
              target="_blank"
              rel="noopener"
              class="inline-flex min-h-11 items-center justify-center gap-2 rounded-md bg-ink px-4 text-sm font-medium text-canvas transition hover:bg-ink-2"
            >
              <Icon name="download" size={15} />Unduh {tag || 'rilis terbaru'}<span class="sr-only">(tab baru)</span>
            </a>
            <a
              href={GH}
              target="_blank"
              rel="noopener"
              class="inline-flex min-h-11 items-center justify-center gap-2 rounded-md border border-line-2 px-4 text-sm text-ink-2 transition hover:border-ink-3 hover:text-ink"
            >
              <Icon name="github" size={15} />Kode sumber{#if stars !== null}<span class="text-ink-3 tabular-nums">
                  {fmtStars(stars)} star
                </span>{/if}<span class="sr-only">(tab baru)</span>
            </a>
          </div>
        </div>
        <pre
          class="min-w-0 overflow-x-auto rounded-xl border border-line bg-canvas p-4 font-mono text-[12.5px] leading-relaxed text-ink-2 sm:p-5"><span
            class="text-ink-3"># unduh arsip untuk OS Anda dari halaman Releases, lalu:</span
          >
tar -xzf sender_{tag || 'v1.1.0'}_linux_amd64.tar.gz
cd sender_{tag || 'v1.1.0'}_linux_amd64
cp .env.example .env   <span class="text-ink-3"># isi ADMIN_PASS, SMTP, WAHA</span>
./sender

<span class="text-ink-3"># atau lengkap dengan WAHA + nginx</span>
git clone {GH}.git && cd sender
cp .env.example .env && make docker-up</pre>
      </div>
    </section>
  </main>

  <footer class="border-t border-line">
    <div
      class="mx-auto flex max-w-[1200px] flex-col gap-4 px-4 py-8 text-[13px] text-ink-3 sm:px-6 md:flex-row md:items-center md:justify-between"
    >
      <span>© {year} Sender · Apache-2.0</span>
      <ul class="flex flex-wrap gap-x-1 gap-y-1">
        {#each [['Dokumentasi API', '/docs/'], ['OpenAPI JSON', '/openapi.json'], ['Changelog', `${GH}/blob/main/CHANGELOG.md`], ['Lisensi', `${GH}/blob/main/LICENSE`], ['Berkontribusi', `${GH}/blob/main/CONTRIBUTING.md`]] as [label, to]}
          <li>
            <a
              href={to}
              target={to.startsWith('http') ? '_blank' : undefined}
              rel={to.startsWith('http') ? 'noopener' : undefined}
              class="inline-flex min-h-11 items-center px-2 transition hover:text-ink"
            >
              {label}
            </a>
          </li>
        {/each}
      </ul>
    </div>
  </footer>
</div>

<style>
  .display {
    font-weight: 510;
    line-height: 1.05;
    letter-spacing: -0.022em;
  }
  .heading {
    color: var(--ink);
    font-weight: 510;
    line-height: 1.13;
    letter-spacing: -0.022em;
  }
  /* gradient floor (DESIGN.md, disetujui pemilik): pijakan cahaya tipis di bawah cuplikan API */
  .hero-floor {
    background: linear-gradient(180deg, rgb(8 9 10 / 0) 10%, rgb(208 214 224 / 0.07) 100%);
  }
  .frame {
    box-shadow: inset 0 0 0 1px var(--line);
  }
</style>
