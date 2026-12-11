<script>
  // Halaman depan publik (sebelum login): branding Sender. Tombol Masuk → #/login.
  import { onMount } from 'svelte'
  import Icon from './Icon.svelte'
  import ThemeToggle from './ThemeToggle.svelte'

  const year = new Date().getFullYear()
  const REPO = 'kobe-boga-utama/sender'
  const GH = `https://github.com/${REPO}`
  const RELEASES = `${GH}/releases/latest`
  let progress = $state(0)
  let scrolled = $state(false)
  let stars = $state(null) // jumlah star GitHub; null = belum/ gagal dimuat
  let tag = $state('') // versi rilis terbaru, mis. v1.0.0

  // info repo publik dari GitHub API; di-cache 10 menit agar tidak kena rate limit (60/jam per IP)
  async function loadRepo() {
    const KEY = 'sender-gh'
    try {
      const c = JSON.parse(sessionStorage.getItem(KEY) || 'null')
      if (c && Date.now() - c.at < 600e3) return ((stars = c.stars), (tag = c.tag))
    } catch {}
    const get = (u) => fetch(`https://api.github.com/repos/${REPO}${u}`, { headers: { Accept: 'application/vnd.github+json' } }).then((r) => (r.ok ? r.json() : null)).catch(() => null)
    const [repo, rel] = await Promise.all([get(''), get('/releases/latest')])
    stars = repo?.stargazers_count ?? null
    tag = rel?.tag_name ?? ''
    if (repo) sessionStorage.setItem(KEY, JSON.stringify({ at: Date.now(), stars, tag }))
  }
  const fmtStars = (n) => (n >= 1000 ? `${(n / 1000).toFixed(1).replace('.0', '')}k` : String(n))

  onMount(() => {
    loadRepo()
    const onScroll = () => {
      const h = document.documentElement.scrollHeight - innerHeight
      progress = h > 0 ? scrollY / h : 0
      scrolled = scrollY > 8
    }
    onScroll()
    addEventListener('scroll', onScroll, { passive: true })
    return () => removeEventListener('scroll', onScroll)
  })

  // navigasi di halaman tanpa mengubah hash (hash dipakai router)
  const go = (id) => document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })

  // muncul perlahan saat discroll ke layar
  function reveal(node, delay = 0) {
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) return
    node.classList.add('rv')
    node.style.transitionDelay = `${delay}ms`
    const io = new IntersectionObserver(([e]) => {
      if (e.isIntersecting) (node.classList.add('rv-in'), io.disconnect())
    }, { threshold: 0.15 })
    io.observe(node)
    return { destroy: () => io.disconnect() }
  }

  const steps = [
    { n: 1, icon: 'key', tone: 'blue', title: 'Hubungkan kanal', desc: 'Scan QR untuk sesi WhatsApp dan isi akun SMTP. Status koneksi terpantau di menu Layanan.' },
    { n: 2, icon: 'pencil', tone: 'violet', title: 'Tulis pesan atau pakai template', desc: 'Variabel seperti {{nama}} terisi per penerima. Tambah lampiran, mention, atau jadwal kirim.' },
    { n: 3, icon: 'check', tone: 'green', title: 'Kirim & pantau', desc: 'Pesan masuk antrean, dikirim bertahap, dan di-retry otomatis bila gagal sementara.' },
  ]
  const TONE = {
    blue: 'bg-blue-600 text-blue-600 dark:text-blue-400',
    violet: 'bg-violet-600 text-violet-600 dark:text-violet-400',
    green: 'bg-emerald-600 text-emerald-600 dark:text-emerald-400',
  }

  const tiles = [
    ['search', 'Riwayat & Cari'], ['clock', 'Jadwal Kirim'], ['refresh', 'Retry Otomatis'], ['x', 'Batalkan Kirim'],
    ['file', 'Template'], ['braces', 'Variabel'], ['clip', 'Lampiran'], ['upload', 'Upload Besar'],
    ['user', 'Mention @'], ['inbox', 'Komunitas WA'], ['shield', 'Opt-out'], ['lock', 'API Key Terenkripsi'],
    ['calendar', 'Batas Harian'], ['eye', 'Preview Pesan'], ['key', 'Idempotency Key'], ['moon', 'Mode Gelap'],
    ['external', 'OpenAPI Docs'], ['sparkle', 'Webhook Status'], ['monitor', 'Multi Sesi'], ['copy', 'Duplikat Template'],
  ]

  const features = [
    { cat: 'WhatsApp', icon: 'chat', title: 'Multi sesi WAHA', desc: 'Beberapa nomor WhatsApp sekaligus, masing-masing dengan QR login, batas kirim harian, dan jeda acak antar pesan.' },
    { cat: 'WhatsApp', icon: 'inbox', title: 'Grup & komunitas', desc: 'Grup tersinkron otomatis per sesi. Komunitas dipisah dari grup, lengkap dengan daftar anggota dan grup pengumuman.' },
    { cat: 'WhatsApp', icon: 'user', title: 'Mention anggota', desc: 'Sebut anggota grup dengan @ langsung dari editor. Preview menampilkan hasil akhirnya sebelum dikirim.' },
    { cat: 'Email', icon: 'mail', title: 'SMTP aman', desc: 'Gmail, Outlook, atau server sendiri lewat SSL/TLS atau STARTTLS dengan login. Status koneksi diuji berkala.' },
    { cat: 'Konten', icon: 'file', title: 'Template & variabel', desc: 'Simpan template HTML dan teks, isi variabel per penerima, dan lihat preview untuk WhatsApp dan Email.' },
    { cat: 'Konten', icon: 'clip', title: 'Lampiran file', desc: 'Kirim dokumen, gambar, atau video. File besar diunggah bertahap dan dikirim lewat tautan bertanda tangan.' },
    { cat: 'Antrean', icon: 'refresh', title: 'Retry & backoff', desc: 'Gagal sementara dicoba ulang dengan jeda bertambah. Gagal permanen bisa dikirim ulang dengan satu klik.' },
    { cat: 'Antrean', icon: 'clock', title: 'Jadwal & pembatalan', desc: 'Atur waktu kirim, pantau antrean per kanal, dan batalkan broadcast yang belum terkirim.' },
    { cat: 'Integrasi', icon: 'braces', title: 'REST API', desc: 'Aplikasi lain cukup memanggil satu endpoint. API key per aplikasi, dokumentasi OpenAPI siap dicoba.' },
  ]

  const flow = [
    { phase: 'Masuk', icon: 'braces', title: 'API / Dashboard', who: 'Aplikasi atau admin' },
    { phase: 'Masuk', icon: 'shield', title: 'Validasi', who: 'Nomor, email, opt-out' },
    { phase: 'Proses', icon: 'clock', title: 'Antrean', who: 'Per kanal & jadwal' },
    { phase: 'Proses', icon: 'send', title: 'Worker', who: 'Jeda, rate & batas harian' },
    { phase: 'Kirim', icon: 'chat', title: 'WAHA · SMTP', who: 'WhatsApp & Email' },
    { phase: 'Pantau', icon: 'check', title: 'Status & Riwayat', who: 'Terkirim · Retry · Gagal' },
  ]
  const PHASE = { Masuk: 'text-blue-600 dark:text-blue-400', Proses: 'text-violet-600 dark:text-violet-400', Kirim: 'text-emerald-600 dark:text-emerald-400', Pantau: 'text-pink-600 dark:text-pink-400' }
</script>

<div class="landing min-h-screen overflow-x-clip bg-surface text-ink">
  <!-- Navbar -->
  <header class="sticky top-0 z-30 transition {scrolled ? 'border-b border-line bg-surface/85 backdrop-blur-md' : 'border-b border-transparent'}">
    <div class="mx-auto flex h-16 max-w-6xl items-center gap-6 px-5">
      <a href="#/" onclick={(e) => (e.preventDefault(), scrollTo({ top: 0, behavior: 'smooth' }))} class="flex items-center gap-2.5">
        <span class="logo grid size-9 place-items-center rounded-xl text-white shadow-sm"><Icon name="send" size={18} /></span>
        <span class="leading-tight">
          <span class="block text-[17px] font-bold tracking-tight">Sender</span>
          <span class="block text-[11px] whitespace-nowrap text-ink-3 max-sm:hidden">Broadcast WA &amp; Email</span>
        </span>
      </a>
      <nav class="hidden items-center gap-1 md:flex">
        {#each [['fitur', 'Fitur'], ['alur', 'Alur Kerja'], ['api', 'API'], ['unduh', 'Unduh']] as [id, label]}
          <button type="button" onclick={() => go(id)} class="rounded-lg px-3 py-1.5 text-[15px] text-ink-2 transition hover:bg-surface-2 hover:text-ink">{label}</button>
        {/each}
        <a href="/docs/" class="rounded-lg px-3 py-1.5 text-[15px] text-ink-2 transition hover:bg-surface-2 hover:text-ink">Dokumentasi</a>
      </nav>
      <div class="ml-auto flex items-center gap-2">
        <a href={GH} target="_blank" rel="noopener" class="hidden items-center overflow-hidden rounded-xl border border-line text-sm font-semibold transition hover:bg-surface-2 sm:inline-flex" title="Beri star Sender di GitHub">
          <span class="flex items-center gap-1.5 px-3 py-2"><Icon name="github" size={16} />Star</span>
          {#if stars !== null}<span class="flex items-center gap-1 border-l border-line px-2.5 py-2 tabular-nums"><Icon name="star" size={13} />{fmtStars(stars)}</span>{/if}
        </a>
        <ThemeToggle />
        <a href="#/login" class="inline-flex items-center gap-1.5 rounded-xl bg-ink px-4 py-2 text-[15px] font-semibold text-surface shadow-sm transition hover:opacity-90">Masuk <Icon name="arrow" size={15} /></a>
      </div>
    </div>
    <div class="progress absolute inset-x-0 -bottom-px h-0.5 origin-left" style="transform: scaleX({progress})"></div>
  </header>

  <!-- Hero -->
  <section class="relative">
    <div class="blob blob-a"></div>
    <div class="blob blob-b"></div>
    <div class="blob blob-c"></div>

    <div class="relative mx-auto grid max-w-6xl items-center gap-12 px-5 pt-14 pb-10 lg:grid-cols-[1.25fr_1fr] lg:pt-20">
      <div use:reveal>
        <span class="inline-flex items-center rounded-full border border-line bg-surface/70 px-3.5 py-1.5 text-[13px] text-ink-2 backdrop-blur">WhatsApp · Email · REST API</span>
        <h1 class="mt-6 text-[2.6rem] leading-[1.05] font-extrabold tracking-[-0.035em] sm:text-6xl">
          Satu pintu untuk<br /><span class="grad-text">semua broadcast</span>
        </h1>
        <p class="mt-6 max-w-xl text-lg leading-relaxed text-ink-2">
          Kirim notifikasi WhatsApp dan Email ke ribuan penerima dari satu dashboard atau satu panggilan API. Antrean, retry, template, dan riwayat pengiriman terurus otomatis.
        </p>
        <div class="mt-8 flex flex-wrap gap-3">
          <a href="#/login" class="inline-flex items-center gap-2 rounded-xl bg-ink px-5 py-3 font-semibold text-surface shadow-sm transition hover:opacity-90">Masuk ke Sender <Icon name="arrow" size={16} /></a>
          <a href={RELEASES} target="_blank" rel="noopener" class="inline-flex items-center gap-2 rounded-xl border border-line bg-surface/70 px-5 py-3 font-semibold backdrop-blur transition hover:bg-surface-2"><Icon name="download" size={16} /> Download {tag}</a>
        </div>
        <div class="mt-5 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm text-ink-2">
          <a href={GH} target="_blank" rel="noopener" class="inline-flex items-center gap-1.5 transition hover:text-ink"><Icon name="github" size={15} />Star di GitHub{#if stars !== null}<span class="inline-flex items-center gap-0.5 rounded-full bg-surface-2 px-2 py-0.5 text-xs font-semibold tabular-nums"><Icon name="star" size={11} />{fmtStars(stars)}</span>{/if}</a>
          <span class="text-ink-3">·</span>
          <span>Open source · Apache-2.0</span>
          <span class="text-ink-3">·</span>
          <a href="/docs/" class="inline-flex items-center gap-1.5 transition hover:text-ink"><Icon name="braces" size={14} />API Docs</a>
        </div>
      </div>

      <!-- cuplikan: chat WA + email + status antrean -->
      <div use:reveal={150} class="relative mx-auto hidden w-full max-w-sm lg:block" aria-hidden="true">
        <div class="float-a rounded-2xl border border-line bg-surface/90 p-4 shadow-xl backdrop-blur">
          <div class="flex items-center gap-2 text-xs text-ink-3">
            <span class="grid size-6 place-items-center rounded-full bg-emerald-500/15 text-emerald-600"><Icon name="chat" size={13} /></span>
            WhatsApp · Mitra Jawa Timur
          </div>
          <div class="mt-3 ml-auto w-[88%] rounded-2xl rounded-tr-sm bg-emerald-500/12 px-3.5 py-2.5 text-sm leading-relaxed dark:bg-emerald-500/15">
            Halo <b class="text-emerald-700 dark:text-emerald-300">@Budi</b>, pengiriman stok minggu ini dijadwalkan Kamis pukul 09.00.
            <span class="mt-1 block text-right text-[11px] text-ink-3">09:41 <span class="text-sky-500">✓✓</span></span>
          </div>
        </div>
        <div class="float-b relative -mt-2 ml-10 rounded-2xl border border-line bg-surface/90 p-4 shadow-xl backdrop-blur">
          <div class="flex items-center gap-2 text-xs text-ink-3">
            <span class="grid size-6 place-items-center rounded-full bg-blue-500/15 text-blue-600"><Icon name="mail" size={13} /></span>
            Email · Laporan Bulanan
          </div>
          <div class="mt-3 space-y-1.5">
            <div class="h-2 w-3/4 rounded-full bg-ink/10"></div>
            <div class="h-2 w-full rounded-full bg-ink/10"></div>
            <div class="h-2 w-2/3 rounded-full bg-ink/10"></div>
          </div>
          <div class="mt-3 flex items-center gap-1.5 text-[11px] text-ink-3"><Icon name="clip" size={12} /> laporan-november.pdf</div>
        </div>
        <div class="float-a absolute -bottom-8 -left-8 flex items-center gap-3 rounded-2xl border border-line bg-surface/95 px-4 py-3 shadow-xl backdrop-blur" style="animation-delay: -3s">
          <span class="grid size-9 place-items-center rounded-xl bg-emerald-600 text-white"><Icon name="check" size={18} /></span>
          <span>
            <span class="block text-lg leading-none font-bold tabular-nums">1.248</span>
            <span class="text-xs text-ink-3">terkirim hari ini</span>
          </span>
        </div>
      </div>
    </div>

    <!-- 3 langkah -->
    <div class="relative mx-auto max-w-6xl px-5 pt-10 pb-20">
      <p use:reveal class="text-xs font-semibold tracking-[0.12em] text-ink-3 uppercase">Mulai dalam 3 langkah · tanpa coding untuk tim non-IT</p>
      <div class="mt-4 grid gap-4 md:grid-cols-3">
        {#each steps as s, i}
          <article use:reveal={i * 120} class="overflow-hidden rounded-2xl border border-line bg-surface shadow-sm transition hover:-translate-y-0.5 hover:shadow-md">
            <div class="mock-bg grid h-40 place-items-center border-b border-line px-6">
              {#if s.n === 1}
                <div class="w-full max-w-[16rem] rounded-xl border border-line bg-surface p-3 shadow-md">
                  <div class="flex items-center gap-3">
                    <div class="qr size-14 shrink-0 rounded-md"></div>
                    <div class="min-w-0 flex-1 space-y-1.5 text-[11px]">
                      <div class="flex items-center justify-between"><span>Sesi default</span><span class="rounded-full bg-emerald-500/15 px-1.5 font-medium text-emerald-700 dark:text-emerald-300">WORKING</span></div>
                      <div class="flex items-center justify-between"><span>SMTP Gmail</span><span class="rounded-full bg-emerald-500/15 px-1.5 font-medium text-emerald-700 dark:text-emerald-300">Terhubung</span></div>
                    </div>
                  </div>
                </div>
              {:else if s.n === 2}
                <div class="w-full max-w-[16rem] rounded-xl border border-line bg-surface p-3 text-[11px] leading-relaxed shadow-md">
                  Yth. <span class="rounded bg-violet-500/15 px-1 font-mono text-violet-700 dark:text-violet-300">{'{{nama}}'}</span>, tagihan
                  <span class="rounded bg-violet-500/15 px-1 font-mono text-violet-700 dark:text-violet-300">{'{{nomor}}'}</span> jatuh tempo
                  <span class="rounded bg-violet-500/15 px-1 font-mono text-violet-700 dark:text-violet-300">{'{{tanggal}}'}</span>.
                  <div class="mt-2 flex gap-1.5">
                    <span class="rounded-md bg-emerald-500/12 px-1.5 py-0.5 text-emerald-700 dark:text-emerald-300">WhatsApp</span>
                    <span class="rounded-md bg-blue-500/12 px-1.5 py-0.5 text-blue-700 dark:text-blue-300">Email</span>
                  </div>
                </div>
              {:else}
                <div class="w-full max-w-[16rem] space-y-1.5 rounded-xl border border-line bg-surface p-3 text-[11px] shadow-md">
                  {#each [['Terkirim', 'bg-emerald-500', '86%'], ['Retry', 'bg-amber-500', '9%'], ['Antre', 'bg-sky-500', '5%']] as [l, c, w]}
                    <div class="flex items-center gap-2"><span class="size-1.5 rounded-full {c}"></span><span class="w-14">{l}</span><span class="h-1.5 flex-1 overflow-hidden rounded-full bg-ink/8"><span class="block h-full rounded-full {c}" style="width:{w}"></span></span></div>
                  {/each}
                </div>
              {/if}
            </div>
            <div class="p-5">
              <div class="flex items-center gap-2.5">
                <span class="grid size-8 place-items-center rounded-lg text-white {TONE[s.tone].split(' ')[0]}"><Icon name={s.icon} size={15} /></span>
                <span class="text-xs font-bold tracking-[0.12em] uppercase {TONE[s.tone].split(' ').slice(1).join(' ')}">Langkah {s.n}</span>
              </div>
              <h3 class="mt-3 text-lg font-semibold tracking-tight">{s.title}</h3>
              <p class="mt-1.5 text-sm leading-relaxed text-ink-2">{s.desc}</p>
            </div>
          </article>
        {/each}
      </div>
    </div>
  </section>

  <!-- Grid kemampuan -->
  <section id="fitur" class="scroll-mt-16 py-20">
    <div class="mx-auto max-w-6xl px-5 text-center" use:reveal>
      <h2 class="text-4xl font-extrabold tracking-[-0.03em] sm:text-5xl">Semua kanal notifikasi,<br />dalam satu Sender</h2>
      <p class="mx-auto mt-4 max-w-2xl text-lg text-ink-2">Ganti skrip kirim yang tersebar di tiap aplikasi dengan satu layanan yang tercatat dan terpantau.</p>
    </div>
    <div class="tile-grid mx-auto mt-12 grid max-w-7xl grid-flow-dense grid-cols-2 sm:grid-cols-4 lg:grid-cols-6" use:reveal>
      {#each [
        { at: 'lg:col-start-2', icon: 'chat', tone: 'bg-emerald-600', label: 'WhatsApp', chips: [['Grup', 'bg-emerald-600'], ['Komunitas', 'bg-teal-600'], ['Mention', 'bg-green-600']] },
        { at: 'lg:col-start-4', icon: 'mail', tone: 'bg-blue-600', label: 'Email', chips: [['SSL/TLS', 'bg-blue-600'], ['STARTTLS', 'bg-indigo-600'], ['HTML', 'bg-sky-600']] },
        { at: 'lg:col-start-2', icon: 'clock', tone: 'bg-amber-500', label: 'Antrean', chips: [['Antre', 'bg-sky-600'], ['Retry', 'bg-amber-500'], ['Terkirim', 'bg-emerald-600']] },
        { at: 'lg:col-start-4', icon: 'braces', tone: 'bg-violet-600', label: 'REST API', chips: [['POST', 'bg-violet-600'], ['/api/v1/messages', 'bg-zinc-700']] },
      ] as h}
        <div class="big col-span-2 row-span-2 flex flex-col items-center justify-end gap-4 p-6 {h.at}">
          <div class="flex w-full max-w-[13rem] flex-wrap justify-center gap-1.5 rounded-xl border border-line bg-surface p-3 shadow-sm">
            {#each h.chips as [t, c]}<span class="rounded-md px-2 py-0.5 text-[11px] font-semibold text-white {c}">{t}</span>{/each}
          </div>
          <div class="flex items-center gap-2 text-lg font-bold"><span class="grid size-7 place-items-center rounded-lg text-white {h.tone}"><Icon name={h.icon} size={15} /></span>{h.label}</div>
        </div>
      {/each}
      {#each tiles as [icon, label]}
        <div class="tile flex flex-col items-center justify-center gap-2 px-2 py-6 text-center text-[13px] text-ink-2">
          <Icon name={icon} size={18} />{label}
        </div>
      {/each}
    </div>
  </section>

  <!-- Daftar fitur -->
  <section class="pb-20">
    <div class="mx-auto max-w-6xl px-5">
      <div class="text-center" use:reveal>
        <h2 class="text-4xl font-extrabold tracking-[-0.03em]">Fitur di Sender</h2>
        <p class="mt-3 text-lg text-ink-2">Dipakai setiap hari untuk notifikasi operasional, tagihan, dan pengumuman.</p>
      </div>
      <div class="mt-12 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {#each features as f, i}
          <article use:reveal={(i % 3) * 90} class="group rounded-2xl border border-line bg-surface p-6 transition hover:-translate-y-0.5 hover:border-brand/40 hover:shadow-md">
            <div class="flex items-center justify-between">
              <span class="grid size-10 place-items-center rounded-xl bg-brand-soft text-brand transition group-hover:scale-105"><Icon name={f.icon} size={19} /></span>
              <span class="rounded-full bg-surface-2 px-2.5 py-0.5 text-[11px] font-semibold tracking-wide text-ink-3 uppercase">{f.cat}</span>
            </div>
            <h3 class="mt-4 text-lg font-semibold tracking-tight">{f.title}</h3>
            <p class="mt-1.5 text-sm leading-relaxed text-ink-2">{f.desc}</p>
          </article>
        {/each}
      </div>
    </div>
  </section>

  <!-- Alur kerja -->
  <section id="alur" class="scroll-mt-16 border-y border-line bg-surface-2/50 py-20">
    <div class="mx-auto max-w-6xl px-5">
      <div class="text-center" use:reveal>
        <h2 class="text-4xl font-extrabold tracking-[-0.03em]">Alur kerja Sender</h2>
        <p class="mx-auto mt-3 max-w-2xl text-lg text-ink-2">Setiap pesan punya jalur yang jelas, dari permintaan sampai status akhir di riwayat.</p>
      </div>
      <ol class="mt-12 grid gap-3 sm:grid-cols-2 lg:grid-cols-6">
        {#each flow as f, i}
          <li use:reveal={i * 80} class="relative rounded-2xl border border-line bg-surface p-5 shadow-sm">
            <span class="text-[11px] font-bold tracking-[0.12em] uppercase {PHASE[f.phase]}">{f.phase}</span>
            <div class="mt-3 flex items-center gap-2.5">
              <span class="grid size-8 shrink-0 place-items-center rounded-full bg-ink text-xs font-bold text-surface">{i + 1}</span>
              <Icon name={f.icon} size={17} />
            </div>
            <h3 class="mt-3 font-semibold">{f.title}</h3>
            <p class="mt-0.5 text-[13px] text-ink-3">{f.who}</p>
            {#if i < flow.length - 1}
              <span class="absolute top-1/2 -right-2.5 z-10 hidden size-5 -translate-y-1/2 place-items-center rounded-full border border-line bg-surface text-ink-3 lg:grid"><Icon name="right" size={12} /></span>
            {/if}
          </li>
        {/each}
      </ol>
    </div>
  </section>

  <!-- API -->
  <section id="api" class="scroll-mt-16 py-20">
    <div class="mx-auto grid max-w-6xl items-center gap-10 px-5 lg:grid-cols-2">
      <div use:reveal>
        <span class="text-xs font-bold tracking-[0.12em] text-violet-600 uppercase dark:text-violet-400">Untuk developer</span>
        <h2 class="mt-3 text-4xl font-extrabold tracking-[-0.03em]">Satu endpoint,<br />dua kanal.</h2>
        <p class="mt-4 text-lg leading-relaxed text-ink-2">Aplikasi internal cukup mengirim satu request. Sender yang mengurus validasi, antrean, jeda kirim, retry, dan pencatatan status tiap penerima.</p>
        <ul class="mt-6 space-y-2.5 text-[15px]">
          {#each ['API key terpisah per aplikasi', 'Status per penerima: antre, terkirim, retry, gagal', 'Dokumentasi OpenAPI interaktif di /docs/'] as t}
            <li class="flex items-center gap-2.5"><span class="grid size-5 place-items-center rounded-full bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"><Icon name="check" size={12} /></span>{t}</li>
          {/each}
        </ul>
        <a href="/docs/" class="mt-8 inline-flex items-center gap-2 rounded-xl border border-line px-5 py-3 font-semibold transition hover:bg-surface-2">Buka dokumentasi API <Icon name="external" size={15} /></a>
      </div>
      <div use:reveal={150} class="overflow-hidden rounded-2xl border border-white/10 bg-[#0f1020] shadow-2xl">
        <div class="flex items-center gap-1.5 border-b border-white/10 px-4 py-3">
          <span class="size-2.5 rounded-full bg-red-400/80"></span><span class="size-2.5 rounded-full bg-amber-400/80"></span><span class="size-2.5 rounded-full bg-emerald-400/80"></span>
          <span class="ml-3 font-mono text-xs text-white/40">POST /api/v1/messages</span>
        </div>
        <pre class="overflow-x-auto p-5 font-mono text-[13px] leading-relaxed text-white/85"><span class="text-pink-300">curl</span> -X POST https://sender/api/v1/messages \
  -H <span class="text-emerald-300">"X-Api-Key: sk_…"</span> \
  -d <span class="text-emerald-300">'{'{'}
    "channels": ["wa", "email"],
    "subject": "Tagihan {'{{nomor}}'}",
    "body": "Halo {'{{nama}}'}, tagihan Anda…",
    "recipients": [{'{'}
      "name": "Budi",
      "phone": "0812…",
      "email": "budi@contoh.id",
      "vars": {'{'} "nomor": "INV-0042" {'}'}
    {'}'}]
  {'}'}'</span>

<span class="text-white/40"># → 202 Accepted</span>
<span class="text-sky-300">{'{'} "message_id": "…", "status": "queued",
  "deliveries": {'{'} "wa": 1, "email": 1 {'}'} {'}'}</span></pre>
      </div>
    </div>
  </section>

  <!-- Open source / self-host -->
  <section id="unduh" class="scroll-mt-16 border-t border-line pt-20 pb-20">
    <div class="mx-auto grid max-w-6xl items-center gap-10 px-5 lg:grid-cols-2">
      <div use:reveal>
        <span class="text-xs font-bold tracking-[0.12em] text-emerald-600 uppercase dark:text-emerald-400">Open source · Apache-2.0</span>
        <h2 class="mt-3 text-4xl font-extrabold tracking-[-0.03em]">Pasang di server sendiri.</h2>
        <p class="mt-4 text-lg leading-relaxed text-ink-2">Satu binary tanpa dependensi, data di SQLite. Tersedia untuk Linux, macOS, dan Windows, atau jalankan lengkap dengan WAHA lewat Docker Compose.</p>
        <div class="mt-8 flex flex-wrap gap-3">
          <a href={RELEASES} target="_blank" rel="noopener" class="inline-flex items-center gap-2 rounded-xl bg-ink px-5 py-3 font-semibold text-surface shadow-sm transition hover:opacity-90"><Icon name="download" size={16} /> Download {tag || 'rilis terbaru'}</a>
          <a href={GH} target="_blank" rel="noopener" class="inline-flex items-center gap-2 rounded-xl border border-line px-5 py-3 font-semibold transition hover:bg-surface-2"><Icon name="star" size={16} /> Star di GitHub{#if stars !== null}<span class="rounded-full bg-surface-2 px-2 py-0.5 text-xs tabular-nums">{fmtStars(stars)}</span>{/if}</a>
        </div>
        <p class="mt-4 text-sm text-ink-3">
          <a href="{GH}/blob/main/CHANGELOG.md" target="_blank" rel="noopener" class="underline-offset-2 hover:text-ink hover:underline">Changelog</a> ·
          <a href="{GH}/releases" target="_blank" rel="noopener" class="underline-offset-2 hover:text-ink hover:underline">Semua rilis</a> ·
          <a href="{GH}/blob/main/CONTRIBUTING.md" target="_blank" rel="noopener" class="underline-offset-2 hover:text-ink hover:underline">Berkontribusi</a>
        </p>
      </div>
      <div use:reveal={150} class="overflow-hidden rounded-2xl border border-white/10 bg-[#0f1020] shadow-2xl">
        <div class="flex items-center gap-1.5 border-b border-white/10 px-4 py-3">
          <span class="size-2.5 rounded-full bg-red-400/80"></span><span class="size-2.5 rounded-full bg-amber-400/80"></span><span class="size-2.5 rounded-full bg-emerald-400/80"></span>
          <span class="ml-3 font-mono text-xs text-white/40">terminal</span>
        </div>
        <pre class="overflow-x-auto p-5 font-mono text-[13px] leading-relaxed text-white/85"><span class="text-white/40"># unduh arsip untuk OS Anda dari halaman Releases, lalu:</span>
<span class="text-pink-300">tar</span> -xzf sender_{tag || 'v1.0.0'}_linux_amd64.tar.gz
<span class="text-pink-300">cd</span> sender_{tag || 'v1.0.0'}_linux_amd64
<span class="text-pink-300">cp</span> .env.example .env   <span class="text-white/40"># isi ADMIN_PASS, SMTP, WAHA</span>
<span class="text-pink-300">./sender</span>
<span class="text-sky-300">level=INFO msg="producer berjalan" addr=:8080</span>

<span class="text-white/40"># atau lengkap dengan WAHA + nginx</span>
<span class="text-pink-300">git</span> clone {GH}.git && <span class="text-pink-300">cd</span> sender
<span class="text-pink-300">cp</span> .env.example .env && <span class="text-pink-300">make</span> docker-up</pre>
      </div>
    </div>
  </section>

  <!-- CTA -->
  <section class="px-5 pb-20">
    <div use:reveal class="cta relative mx-auto max-w-6xl overflow-hidden rounded-3xl px-6 py-16 text-center text-white sm:py-20">
      <div class="cta-grid"></div>
      <div class="relative">
        <span class="logo mx-auto grid size-16 place-items-center rounded-2xl text-white shadow-lg ring-4 ring-white/20"><Icon name="send" size={30} /></span>
        <h2 class="mt-6 text-4xl font-extrabold tracking-[-0.03em] sm:text-5xl">Siap kirim broadcast pertama?</h2>
        <p class="mx-auto mt-4 max-w-xl text-lg text-white/80">Masuk ke dashboard, atau unduh Sender dan pasang di server Anda sendiri. Gratis dan open source.</p>
        <div class="mt-8 flex flex-wrap justify-center gap-3">
          <a href="#/login" class="inline-flex items-center gap-2 rounded-xl bg-white px-6 py-3 font-semibold text-indigo-900 shadow transition hover:bg-white/90">Masuk ke Sender <Icon name="arrow" size={16} /></a>
          <a href={RELEASES} target="_blank" rel="noopener" class="inline-flex items-center gap-2 rounded-xl border border-white/30 bg-white/10 px-6 py-3 font-semibold backdrop-blur transition hover:bg-white/20"><Icon name="download" size={16} /> Download {tag}</a>
          <a href={GH} target="_blank" rel="noopener" class="inline-flex items-center gap-2 rounded-xl border border-white/30 bg-white/10 px-6 py-3 font-semibold backdrop-blur transition hover:bg-white/20"><Icon name="github" size={16} /> Star{#if stars !== null}<span class="inline-flex items-center gap-0.5 rounded-full bg-white/20 px-2 py-0.5 text-xs tabular-nums"><Icon name="star" size={11} />{fmtStars(stars)}</span>{/if}</a>
        </div>
        <div class="mt-6 flex flex-wrap justify-center gap-x-6 gap-y-2 text-sm text-white/80">
          {#each ['WhatsApp & Email', 'Open source Apache-2.0', 'Self-hosted'] as t}
            <span class="flex items-center gap-1.5"><span class="grid size-4 place-items-center rounded-full bg-white/20"><Icon name="check" size={10} /></span>{t}</span>
          {/each}
        </div>
      </div>
    </div>
  </section>

  <!-- Footer -->
  <footer class="border-t border-line">
    <div class="mx-auto grid max-w-6xl gap-10 px-5 py-12 sm:grid-cols-2 lg:grid-cols-[1.6fr_1fr_1fr_1fr]">
      <div>
        <div class="flex items-center gap-2.5">
          <span class="logo grid size-9 place-items-center rounded-xl text-white"><Icon name="send" size={18} /></span>
          <span class="leading-tight"><span class="block font-bold">Sender</span><span class="block text-xs text-ink-3">Broadcast WA &amp; Email</span></span>
        </div>
        <p class="mt-4 max-w-xs text-sm leading-relaxed text-ink-2">Layanan broadcast notifikasi WhatsApp dan Email dengan API, antrean, template, dan riwayat pengiriman.</p>
      </div>
      {#each [
        ['Produk', [['Fitur', () => go('fitur')], ['Alur kerja', () => go('alur')], ['API', () => go('api')]]],
        ['Panduan', [['Dokumentasi API', '/docs/'], ['OpenAPI JSON', '/openapi.json'], ['Changelog', `${GH}/blob/main/CHANGELOG.md`]]],
        ['Proyek', [['GitHub', GH], ['Download', RELEASES], ['Lisensi Apache-2.0', `${GH}/blob/main/LICENSE`], ['Masuk ke Sender', '#/login']]],
      ] as [head, links]}
        <div>
          <p class="text-xs font-bold tracking-[0.12em] uppercase">{head}</p>
          <ul class="mt-4 space-y-2.5 text-[15px] text-ink-2">
            {#each links as [label, to]}
              <li>
                {#if typeof to === 'function'}<button type="button" onclick={to} class="transition hover:text-ink">{label}</button>
                {:else}<a href={to} target={to.startsWith('http') ? '_blank' : undefined} rel={to.startsWith('http') ? 'noopener' : undefined} class="transition hover:text-ink">{label}</a>{/if}
              </li>
            {/each}
          </ul>
        </div>
      {/each}
    </div>
    <div class="border-t border-line">
      <div class="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-5 py-5 text-sm text-ink-3">
        <span>© {year} Sender · Apache-2.0</span>
        <button type="button" onclick={() => scrollTo({ top: 0, behavior: 'smooth' })} class="inline-flex items-center gap-1 font-medium text-ink-2 transition hover:text-ink">Kembali ke atas <span class="-rotate-90"><Icon name="arrow" size={13} /></span></button>
      </div>
    </div>
  </footer>
</div>

<style>
  .landing { font-feature-settings: 'cv11', 'ss01'; }
  .logo { background: linear-gradient(135deg, #4f46e5 0%, #7c3aed 55%, #db2777 100%); }
  .progress { background: linear-gradient(90deg, #4f46e5, #7c3aed, #db2777); transition: transform 0.1s linear; }
  .grad-text {
    background: linear-gradient(90deg, #4f46e5 0%, #7c3aed 45%, #db2777 100%);
    -webkit-background-clip: text;
    background-clip: text;
    color: transparent;
  }
  :global(.dark) .grad-text { background-image: linear-gradient(90deg, #818cf8 0%, #c084fc 45%, #f472b6 100%); }

  .blob { position: absolute; border-radius: 9999px; filter: blur(90px); pointer-events: none; opacity: 0.45; }
  .blob-a { width: 34rem; height: 34rem; top: -12rem; right: -8rem; background: #f9a8d4; }
  .blob-b { width: 30rem; height: 30rem; top: 8rem; left: 38%; background: #93c5fd; opacity: 0.4; }
  .blob-c { width: 26rem; height: 26rem; top: 14rem; left: -12rem; background: #c4b5fd; }
  :global(.dark) .blob { opacity: 0.18; }

  .mock-bg { background: radial-gradient(ellipse at 50% 0%, color-mix(in oklab, var(--brand) 9%, transparent), transparent 70%); }
  .qr {
    background:
      conic-gradient(from 90deg at 30% 30%, var(--ink) 25%, transparent 0) 0 0 / 8px 8px,
      linear-gradient(var(--surface), var(--surface));
    outline: 3px solid var(--ink);
    outline-offset: -3px;
    opacity: 0.85;
  }

  /* grid kemampuan: garis tipis antar sel, tepi kiri-kanan memudar */
  .tile-grid {
    mask-image: linear-gradient(90deg, transparent, black 12%, black 88%, transparent);
    border-top: 1px solid var(--line);
  }
  .tile, .big { border-right: 1px solid var(--line); border-bottom: 1px solid var(--line); }
  .tile { transition: color 0.15s, background-color 0.15s; }
  .tile:hover { color: var(--ink); background: var(--surface-2); }
  .big { background: radial-gradient(ellipse at 50% 20%, color-mix(in oklab, var(--brand) 10%, transparent), transparent 70%); }

  .cta { background: linear-gradient(135deg, #4338ca 0%, #4f46e5 40%, #7c3aed 75%, #db2777 120%); }
  .cta-grid {
    position: absolute;
    inset: 0;
    background-image:
      linear-gradient(rgb(255 255 255 / 0.07) 1px, transparent 1px),
      linear-gradient(90deg, rgb(255 255 255 / 0.07) 1px, transparent 1px);
    background-size: 36px 36px;
    mask-image: radial-gradient(ellipse at center, black 20%, transparent 75%);
  }

  .float-a { animation: float 7s ease-in-out infinite; }
  .float-b { animation: float 7s ease-in-out -3.5s infinite; }
  @keyframes float { 50% { transform: translateY(-8px); } }

  :global(.rv) { opacity: 0; transform: translateY(16px); transition: opacity 0.6s ease, transform 0.6s ease; }
  :global(.rv.rv-in) { opacity: 1; transform: none; }
  @media (prefers-reduced-motion: reduce) {
    .float-a, .float-b { animation: none; }
  }
</style>
