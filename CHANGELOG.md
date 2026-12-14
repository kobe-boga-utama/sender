# Changelog

Semua perubahan penting pada Sender dicatat di file ini.
Format mengikuti [Keep a Changelog](https://keepachangelog.com/id-ID/1.1.0/) dan versi mengikuti
[Semantic Versioning](https://semver.org/lang/id/).

## [Unreleased]

### Diubah

- Default `WA_GROUP_SYNC_MIN` naik dari 5 menjadi 30 menit untuk mengurangi risiko `rate-overlimit` dari WhatsApp.
  Instalasi yang sudah menyetel nilainya sendiri tidak terpengaruh.

### Diperbaiki

- Sync grup WA tidak lagi terus memanggil WAHA saat WhatsApp menolak dengan `rate-overlimit` (429): sync manual dan
  berkala untuk sesi itu ditunda 15 menit (berlipat dua bila masih ditolak, maks. 2 jam) dan kembali normal setelah
  berhasil. Sync manual selama jeda dibalas 429 dengan `Retry-After`, dan cooldown-nya tidak lagi dihapus.

## [1.2.0] - 2026-12-13

Cloudflare Tunnel, pembatas percobaan login, stack dev dengan hot reload, pemilih jadwal kirim, serta worker yang
lebih tahan banting saat shutdown dan error.

### Ditambahkan

- **Cloudflare Tunnel**: stack dev punya profil `dev-tunnel` (tunnel bertoken, `DEV_PUBLIC_URL`) dan `quick-tunnel`
  (URL acak `*.trycloudflare.com`, `make dev-tunnel-url`); produksi lewat service cloudflared di
  `docker-compose.override.yml` (contoh di README). Token di `.env.cloudflared`/`.env.cloudflared-dev`, tidak ikut
  masuk ke environment kontainer aplikasi.
- nginx mendengarkan port 8000 khusus tunnel (tidak dipublish) yang memakai `CF-Connecting-IP` sebagai IP klien.
  Port itu hanya menerima koneksi dari network internal `sender-tunnel` (`TUNNEL_SUBNET`, alias `nginx-tunnel`),
  yang ditambahkan lewat `docker-compose.override.yml`; kontainer lain di `main-network` mendapat `403`.
  `docker-compose.yml` tidak membuat network baru, jadi server tanpa override tidak berubah.
- **Stack dev di kontainer** (`docker-compose.dev.yml`, `make dev`): producer/worker dibangun ulang otomatis (air),
  UI lewat Vite HMR di `:5173`; database, port, dan sesi WhatsApp terpisah sehingga bisa jalan bersama produksi.
- **Pemilih tanggal-jam** untuk "Waktu kirim" (kalender, jam/menit kelipatan 5, pilihan cepat); waktu yang sudah
  lewat tidak bisa dipilih.
- Kontak terpilih (tag atau dari halaman Kontak) langsung ditulis ke kotak penerima sehingga terlihat dan bisa
  diedit; alamat opt-out tidak dimasukkan. `GET /api/v1/contacts` menerima `?ids=a,b`.
- Audit log: paginasi bernomor; halaman, filter, dan kata kunci tersimpan di URL. Filter aksi dan sumber memakai
  dropdown.
- `SHUTDOWN_GRACE_SEC` (default 8, `docker-compose.yml` 60 dengan `stop_grace_period: 75s`): masa tenggang bagi
  kiriman yang sedang berjalan saat worker dihentikan.
- Migrasi `0015_deliveries_sent`: index `deliveries (channel, sent_at)` untuk hitungan batas harian WA, yang
  sebelumnya memindai semua delivery WA di setiap putaran worker.

### Keamanan

- Login UI dibatasi 10 percobaan gagal per IP (IPv6 per /64) per 15 menit (`429`, tercatat `login.locked` di audit
  log); percobaan dipesan sebelum password diperiksa sehingga request paralel tidak bisa melewati batas, dan peta
  percobaan yang penuh tidak membuka kunci IP yang sedang terkunci.
- Selama `ADMIN_PASS` masih bawaan (`admin`, `ganti-ini`, kosong), login hanya diterima dari IP lokal.
- `TRUSTED_PROXIES` dev memakai nama kontainer, bukan nama service yang bisa dipakai project lain di network `lerd`.
- Proxy Vite dev tidak lagi meneruskan `/webhooks/*`, meneruskan IP klien lewat `X-Forwarded-For`, dan membuang
  `X-Real-IP` kiriman klien.

### Diubah

- `make dev-down` dan `make docker-down` menghentikan service dari semua profil, jadi network bisa dihapus walau
  `COMPOSE_PROFILES` sudah diganti.
- Semua `<select>` bawaan browser di UI diganti komponen `SelectMenu`.
- Kode Go dimodernisasi sesuai saran gopls (`range` over int, `SplitSeq`, `maps.Copy`, `errors.AsType`,
  `strings.CutLast`, `WaitGroup.Go`); tanpa perubahan perilaku.

### Diperbaiki

- Worker: pesan yang sudah diterima provider tetap tercatat `sent` walau worker dihentikan tepat setelahnya
  (sebelumnya tertahan di `sending` lalu **dikirim ulang** setelah klaim kedaluwarsa); pencatatan dicoba ulang 3x.
- Worker: shutdown tidak lagi langsung memotong kiriman yang sedang berjalan (mis. WA multi-bagian); setelah masa
  tenggang habis, delivery kembali ke antrean.
- Worker: panic di provider hanya menggagalkan delivery itu, tidak mematikan service; goroutine worker yang panic
  dijalankan ulang.
- Worker: gagal menyiapkan lampiran tunduk pada `MAX_ATTEMPTS` (sebelumnya bisa dicoba ulang tanpa batas); file
  lampiran yang hilang di disk langsung `failed` tanpa memanggil provider.
- Worker: jeda retry dibatasi 6 jam (sebelumnya bisa overflow dan memicu panic pada percobaan ke-sekian).
- Worker: error database saat mencatat status delivery dan saat menghitung batas harian WA kini tercatat di log;
  status sesi WAHA diperiksa paralel.
- UI: `svelte.config.js` tanpa `vitePreprocess` agar bisa dimuat ekstensi Svelte VS Code; nilai awal prop dibaca
  lewat `untrack`.

## [1.1.0] - 2026-12-12

Fase 2: callback status, bounce email, buku kontak, audit log, serta tampilan baru yang gelap dan ramah ponsel.

### Ditambahkan

- **`callback_url`** di `POST /api/v1/messages`: worker mengirim event status delivery (`delivery.sent`, `delivered`,
  `read`, `failed`, `skipped`, `bounced`) dan status akhir broadcast (`message.completed|partial|cancelled`) ke URL
  klien, ditandatangani HMAC SHA-256 (`CALLBACK_SECRET`), dengan outbox, retry backoff, dan riwayat per broadcast
  (`GET /api/v1/messages/{id}/callbacks`, kirim ulang yang gagal). Event satu broadcast dikirim berurutan. Callback
  ke alamat loopback/privat diblokir secara default (`CALLBACK_BLOCK_PRIVATE=true`).
- **Bounce email**: penolakan `RCPT TO` yang jelas menyatakan alamat tidak ada (kode 5.1.x/5.2.1 atau "user unknown"
  dsb.; bukan 550 karena relay/SPF/spam) ditandai hard bounce; webhook `POST /webhooks/bounce` (token lewat header,
  bukan query string) menerima laporan JSON atau email DSN mentah. Hard bounce otomatis masuk opt-out; delivery
  menampilkan `bounce`. Bounce tanpa Message-ID hanya mengubah delivery bila alamatnya cuma menerima satu email
  dalam 30 hari.
- **Kontak, tag & impor CSV**: buku kontak dengan variabel & tag, impor/ekspor CSV (upsert, laporan per baris,
  dry-run), aksi massal, dan broadcast ke tag/kontak lewat field `contacts`. Menu **Kontak** di UI.
- **Opt-out**: alasan opt-out (`unsubscribe`, `stop`, `bounce`, `manual`), API & tab UI untuk melihat, menambah, dan
  menghapus alamat.
- **Audit log**: jejak aksi UI, API, publik, dan sistem (menu **Audit**, `AUDIT_TTL_DAYS`). IP klien dari
  `X-Real-IP`/`X-Forwarded-For` hanya dipercaya dari `TRUSTED_PROXIES`; `login.failed` dibatasi 1/menit per IP.
- **Impor CSV penerima** di form Buat broadcast (tombol atau seret file): CSV dibaca di browser, diubah ke format kotak
  penerima, dan langsung tampil di kotak itu untuk diperiksa/diedit; bisa dibatalkan.
- Migrasi `0014_phase2`.

### Diperbaiki

- Impor kontak: file CSV > 20 MB ditolak dengan `413` (sebelumnya dipotong diam-diam); nomor baris pada laporan error
  mengikuti baris di file walau ada field multi-baris.
- Ekspor kontak: kolom email ikut dinetralkan dari formula injection; nilai berawalan `'` dikembalikan saat impor; nama
  variabel yang bentrok dengan header baku (`nama`, `wa`, `tag`, …) diekspor sebagai `var:nama` agar bisa diimpor ulang.
- Broadcast: satu alamat per kanal hanya dikirimi sekali walau muncul di penerima eksplisit dan tag/kontak.
- `delivery.skipped` kini juga dikirim untuk penerima yang langsung dilewati saat broadcast dibuat; hard bounce juga
  mengirim `delivery.failed`.
- Anti-SSRF: alamat IPv6 yang membungkus IPv4 internal (NAT64, 6to4, IPv4-compatible, Teredo) dan rentang khusus
  (198.18.0.0/15, 192.0.0.0/24, dokumentasi, 240.0.0.0/4) ikut diblokir.
- `TRUSTED_PROXIES` berisi hostname di-resolve dengan batas waktu di luar lock dan hasil terakhir dipertahankan bila gagal.
- `POST /messages/{id}/callbacks/retry` membalas `500` (bukan `404`) pada kegagalan database.

### Diubah

- **Tampilan baru**: UI memakai satu tema gelap (font Inter, aksen lime untuk aksi utama). Tombol ganti tema terang/gelap
  dihapus.
- **Ramah ponsel**: di ponsel ada bar atas dengan tombol **Menu** yang membuka navigasi; di tablet dan desktop sidebar
  bisa diciutkan menjadi deretan ikon. Target sentuh minimal 44px, tabel diringkas di layar sempit.
- Fokus keyboard selalu terlihat dan animasi dimatikan bila sistem meminta `prefers-reduced-motion`.
- `provider.go` dipecah per layanan (WAHA, email); tidak ada perubahan perilaku.

## [1.0.0] - 2026-12-11

Rilis publik pertama Sender: layanan broadcast notifikasi WhatsApp & Email self-hosted dalam satu binary Go.

### Fitur utama

- **Broadcast WhatsApp & Email** lewat satu endpoint `POST /api/v1/messages`: kanal `wa` dan/atau `email`,
  sampai `MAX_RECIPIENTS` penerima per broadcast, variabel per penerima (`{{nama}}`), jadwal kirim
  (`scheduled_at`), dan `Idempotency-Key`.
- **Antrean & worker**: pengiriman bertahap per kanal, retry dengan backoff (`MAX_ATTEMPTS`), pembatalan broadcast,
  kirim ulang delivery gagal (per item atau sekaligus), serta retensi riwayat.
- **WhatsApp via WAHA**: multi sesi dengan QR login dari UI, jeda acak antar pesan, batas kirim harian per sesi,
  status terkirim/dibaca dari webhook WAHA (HMAC SHA-512), dan mode mock bila `WAHA_URL` kosong.
- **Grup & komunitas WhatsApp**: cache grup per sesi di SQLite dengan sync berkala dan manual; komunitas dipisah
  dari grup, lengkap dengan anggota, subgrup, dan grup pengumuman. Pengiriman ke induk komunitas ditolak dengan
  petunjuk id grup pengumumannya.
- **Mention WhatsApp**: sebut anggota grup dengan `@` atau `mentions: ["all"]`, dengan preview di UI.
- **Email via SMTP**: `SMTP_ENCRYPTION` `ssl` / `tls` (STARTTLS) / `none` / `auto`, login AUTH PLAIN atau LOGIN,
  TLS minimal 1.2, siap untuk Gmail (App Password) dan Outlook. Kuota harian Gmail (`5.4.5`) di-retry sebagai
  gagal sementara; status koneksi SMTP diuji berkala (login penuh, cache 1 menit).
- **Template** HTML/teks dengan isi khusus WhatsApp, preview render tanpa mengirim, dan duplikat template.
- **Lampiran file**: unggah biasa maupun bertahap (resumable), dikirim ke WAHA lewat URL bertanda tangan;
  file besar dikirim sebagai tautan.
- **Opt-out**: link unsubscribe per penerima, penerima yang opt-out dilewati otomatis.
- **API key** per aplikasi, disimpan terenkripsi, dengan rate limit per pemanggil (`API_RATE_LIMIT`).
- **Dashboard web** (Svelte 5 + Tailwind, di-embed ke binary):
  - menu Layanan berbasis card: statistik antrean, card per sesi WhatsApp, dan card Email;
  - tes kirim WhatsApp & Email dalam modal dialog;
  - Riwayat dengan filter tanggal dan status, detail per penerima;
  - editor broadcast & template, halaman Grup WA, manajemen API key;
  - mode gelap, tampilan HP;
  - landing page publik sebelum login.
- **Dokumentasi API** OpenAPI 3 di `/openapi.json` dan referensi interaktif (Scalar, tanpa CDN) di `/docs/`.
- **Deploy**: satu binary dengan mode `all` / `producer` / `worker`, SQLite (WAL, migrasi berversi otomatis),
  Docker Compose berisi nginx, producer, worker, dan WAHA. File `.env` dibaca otomatis (nilai berkutip dan
  komentar di akhir baris didukung).
- **CLI**: `sender apikey` (buat, daftar, cabut), `sender seed` (data demo dashboard), `sender reset`,
  `sender version`.

### Proyek

- Lisensi [Apache-2.0](https://github.com/kobe-boga-utama/sender/blob/main/LICENSE), [NOTICE](https://github.com/kobe-boga-utama/sender/blob/main/NOTICE), [SECURITY.md](https://github.com/kobe-boga-utama/sender/blob/main/SECURITY.md) (lapor celah secara privat), dan
  [CONTRIBUTING.md](https://github.com/kobe-boga-utama/sender/blob/main/CONTRIBUTING.md).
- CI GitHub Actions: build UI, cek `web/dist`, `gofmt`, `go vet`, `go test -race`, build binary dan image Docker.
- Rilis otomatis dari tag `v*`: binary Linux, macOS, dan Windows beserta `checksums.txt`.

### Catatan

- WhatsApp dikirim lewat WAHA, API WhatsApp tidak resmi. Lihat peringatan di [README](https://github.com/kobe-boga-utama/sender/blob/main/README.md).
- Belum dicakup: kontak/tag/impor CSV, `callback_url`, penanganan bounce email, audit log.

[Unreleased]: https://github.com/kobe-boga-utama/sender/compare/v1.2.0...HEAD
[1.2.0]: https://github.com/kobe-boga-utama/sender/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/kobe-boga-utama/sender/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/kobe-boga-utama/sender/releases/tag/v1.0.0
