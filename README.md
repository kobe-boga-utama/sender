# Sender: Broadcast Notification WA & Email

[![CI](https://github.com/kobe-boga-utama/sender/actions/workflows/ci.yml/badge.svg)](https://github.com/kobe-boga-utama/sender/actions/workflows/ci.yml)
[![Lisensi: Apache-2.0](https://img.shields.io/badge/lisensi-Apache--2.0-blue.svg)](LICENSE)

Layanan broadcast notifikasi **WhatsApp** (via [WAHA](https://waha.devlike.pro/)) dan **Email** (SMTP) dengan API,
antrean, retry, opt-out, template, lampiran file, dan dashboard web.

Implementasi PRD (MVP, FR-01…FR-12) plus fase 2: opt-out, cancel, retry, `callback_url`, bounce email,
kontak/tag/impor CSV, dan audit log.

| Komponen | Teknologi |
|---|---|
| Backend | Go 1.27 (`net/http`, tanpa framework) |
| Database | SQLite (WAL, migrasi berversi) |
| UI | Svelte 5 + Tailwind 4 (Vite), di-embed ke binary |
| Deploy | nginx + WAHA (GOWS) lewat Docker Compose |

> [!WARNING]
> **WhatsApp tidak resmi.** Pengiriman WA memakai [WAHA](https://waha.devlike.pro/), API WhatsApp tidak resmi yang
> berjalan sebagai service terpisah. Sender tidak berafiliasi dengan WhatsApp/Meta. Pemakaian bisa melanggar
> Ketentuan Layanan WhatsApp dan nomor dapat diblokir. Kirim hanya ke penerima yang bersedia, patuhi aturan anti-spam
> dan perlindungan data yang berlaku, dan gunakan dengan risiko sendiri.
>
> **Kredensial bawaan.** Tanpa `ADMIN_USER`/`ADMIN_PASS`, login UI adalah `admin`/`admin`. Ganti sebelum Sender bisa
> diakses dari jaringan, dan isi semua secret di `.env` dengan nilai acak. Lihat [SECURITY.md](SECURITY.md).

## Daftar isi

- [Arsitektur](#arsitektur)
- [Mulai cepat](#mulai-cepat)
- [Deploy dengan Docker Compose](#deploy-dengan-docker-compose) · [Cloudflare Tunnel](#cloudflare-tunnel)
- [Konfigurasi](#konfigurasi)
- [API](#api)
- [Fitur](#fitur):
  [template](#template-broadcast) ·
  [grup WA & mention](#grup-whatsapp--mention) ·
  [lampiran](#lampiran-file) ·
  [kontak](#kontak-tag--impor-csv) ·
  [callback](#callback-status-callback_url) ·
  [bounce](#bounce-email) ·
  [audit](#audit-log) ·
  [riwayat & retensi](#riwayat--retensi)
- [UI admin](#ui-admin)
- [Database](#database) · [Kontribusi](#kontribusi) · [Lisensi](#lisensi)

## Arsitektur

```mermaid
flowchart TB
    nginx("nginx")
    producer("Producer (API)")
    ui("Message UI")
    db("SQLite<br/>messages + deliveries (antrean)")
    wwa("Worker WA<br/>rate limit + retry")
    wem("Worker Email<br/>rate limit + retry")
    waha("WAHA")
    smtp("SMTP / provider email")
    rcpt("Penerima (user notification)")

    nginx -->|"/api/v1"| producer
    nginx -->|"/ (login)"| ui
    ui -->|"buat broadcast"| producer
    ui -->|"baca status"| db
    producer -->|"tulis, 1 transaksi"| db
    db <-->|"klaim + update status"| wwa
    db <-->|"klaim + update status"| wem
    wwa -->|"kirim pesan"| waha
    wem -->|"kirim email"| smtp
    waha -->|"webhook ack + STOP"| producer
    waha --> rcpt
    smtp --> rcpt

    classDef worker fill:#e3eefa,stroke:#2b7bd6,stroke-width:2px,color:#1f2328
    class wwa,wem worker
    linkStyle 2,5,6,7,8,9 stroke:#2b7bd6,stroke-width:2px
```

- **producer**: REST API `/api/v1`, UI admin, webhook WAHA, link unsubscribe, unduhan lampiran bertanda tangan.
- **worker**: mengambil delivery dari antrean lalu mengirim WA dan email, dengan retry dan backoff (`MAX_ATTEMPTS`).
  - WA: jeda acak antara `WA_MIN_DELAY_SEC` dan `WA_MAX_DELAY_SEC`, batas harian per sesi.
  - Email: laju `EMAIL_RATE_PER_SEC`, paralelisme `EMAIL_WORKERS`.
  - Juga mengirim callback status ke `callback_url` klien, menjalankan retensi, dan menyinkronkan grup WA per sesi
    ke SQLite (`WA_GROUP_SYNC_MIN`).

Satu binary `sender` punya tiga mode: `sender` (= `all`, producer + worker), `sender producer`, dan `sender worker`.
Mode-mode ini berbagi file SQLite yang sama, jadi harus berjalan di satu host.

### Struktur repo

| Path | Isi |
|---|---|
| `cmd/sender/` | entrypoint & CLI (`all`/`producer`/`worker`, `apikey`, `seed`, `reset`) |
| `internal/api/` | HTTP handler: messages, templates, files, uploads, grup WA, kontak, opt-out, callback, audit, UI, webhook |
| `internal/worker/` | pemrosesan antrean, retry, retensi, sync grup WA, pengirim callback |
| `internal/provider/` | WAHA (pesan, sesi, grup), mock WA, SMTP, parser DSN bounce, lampiran, token/URL bertanda tangan |
| `internal/store/` | akses SQLite, migrasi (`migrations/NNNN_*.sql`), enkripsi API key, kontak, audit, seed |
| `internal/validate/` | validasi & normalisasi nomor/email/id grup/mention, render isi |
| `internal/config/` | konfigurasi dari environment |
| `web/` | UI Svelte (`ui/`), `public/openapi.json`, halaman `/docs/` (Scalar) |
| `deploy/nginx.conf` | reverse proxy (dipakai docker compose) |

## Mulai cepat

### Unduh binary

Binary siap pakai untuk Linux, macOS, dan Windows (amd64/arm64) tersedia di
[Releases](https://github.com/kobe-boga-utama/sender/releases/latest), lengkap dengan `checksums.txt`.

1. Ekstrak arsipnya.
2. Salin `.env.example` menjadi `.env`.
3. Jalankan `./sender` (cek versi dengan `./sender version`).

Perubahan tiap versi dicatat di [CHANGELOG.md](CHANGELOG.md).

### Menjalankan dari source

Butuh Go 1.27+ dan Node 22+.

```bash
cp .env.example .env          # sesuaikan; binary otomatis membaca .env (env yang sudah di-set lebih diutamakan)
make dev                      # semua di kontainer + hot reload → http://localhost:5173 (lihat di bawah)
# atau build penuh (UI + binary):
make build && ./bin/sender
```

- **UI:** http://localhost:8080 (`SENDER_ADDR`, default `:8080`). Login default `admin` / `admin`
  (ganti via `ADMIN_USER`/`ADMIN_PASS`).
- **Dev dengan hot reload (`make dev`):** seluruh stack berjalan di kontainer lewat `docker-compose.dev.yml`
  (project `sender-dev`), terpisah dari stack produksi: nama kontainer, volume database, port, dan sesi WAHA
  sendiri, jadi `make dev` dan `make docker-up` bisa jalan bersamaan.
  - UI dengan HMR: http://localhost:5173 (Vite, rute server diproksikan ke producer). API langsung: http://localhost:8081.
  - Producer dan worker memakai stage `dev` di Dockerfile: source di-mount ke `/src`, dan
    [air](https://github.com/air-verse/air) (`.air.toml`) membangun ulang saat file `*.go` berubah.
  - WhatsApp dev memakai sesi sendiri di `./sessions-dev`; sambungkan sekali lewat menu **Layanan** (scan QR).
    Email ke Mailpit di jaringan `lerd` (`SMTP_HOST=lerd-mailpit`), sama seperti produksi.
  - Ctrl+C hanya berhenti mengikuti log; `make dev-logs` untuk melihat lagi, `make dev-down` untuk menghentikan.
  - Port bisa diganti: `UI_DEV_PORT=5174 API_DEV_PORT=8082 make dev`.
- **API key pertama** dicetak di log saat start (hanya sekali).
- **Test:** `make test`.

**WA mock.** Bila `WAHA_URL` kosong, WA memakai mock: nomor berakhiran `0000` gagal permanen, `9999` gagal sementara
(untuk uji retry), dan ack delivered/read disimulasikan.

**Email lokal (Mailpit).** Hasil kiriman terlihat di http://localhost:8025. Isi `EMAIL_INBOX_URL` agar link inbox
muncul di UI. `.env.example` memakai host docker `lerd-mailpit`.

```env
SMTP_HOST=127.0.0.1
SMTP_PORT=1025
SMTP_ENCRYPTION=none
```

**Email sungguhan (Gmail).** Akun wajib 2FA dan memakai App Password; password login Google ditolak.

```env
SMTP_HOST=smtp.gmail.com
SMTP_PORT=587
SMTP_ENCRYPTION=tls
SMTP_USER=akun@gmail.com
SMTP_PASSWORD=<App Password 16 huruf>
SMTP_FROM=Nama <akun@gmail.com>
```

- Gmail membatasi ±500 email/hari dan memblokir login beruntun, jadi turunkan `EMAIL_RATE_PER_SEC` (mis. 1) dan
  `EMAIL_WORKERS`.
- Penolakan kuota (`5.4.5`) dianggap gagal sementara dan di-retry.
- Status email di menu **Layanan** menguji TLS + login (di-cache 1 menit).

### Perintah Make

| Target | Keterangan |
|---|---|
| `make dev` / `make dev-down` / `make dev-logs` | stack dev di kontainer dengan hot reload (UI :5173, API :8081), terpisah dari produksi / hentikan / log |
| `make dev-tunnel-url` | URL Quick Tunnel dev yang aktif (lihat [Cloudflare Tunnel](#cloudflare-tunnel)) |
| `make build` / `make run` | build UI + binary ke `bin/sender` / build lalu jalankan |
| `make ui` | `npm install && npm run build` di `web/` |
| `make test` | `go test ./...` |
| `make reset` / `make docker-reset` | hapus semua message, delivery, event & antrean (API key, template & opt-out tetap) |
| `make seed` / `make seed-clear` | isi / hapus data demo statistik dashboard (24 jam terakhir, `SEED_TZ`, default `Asia/Jakarta`; tidak mengirim apa pun) |
| `make docker-seed` / `make docker-seed-clear` | sama, di stack docker |
| `make apikey NAME=crm` / `apikey-list` / `apikey-revoke KEY=crm` | kelola API key (lokal) |
| `make docker-apikey NAME=…` / `docker-apikey-list` / `docker-apikey-revoke KEY=…` | kelola API key (docker) |
| `make docker-up` / `docker-down` / `docker-logs` / `docker-build` | kelola stack docker compose |

## Deploy dengan Docker Compose

```bash
cp .env.example .env                     # isi semua secret & PUBLIC_URL
docker network create main-network       # network eksternal yang dipakai compose (sekali saja)
make docker-up                           # nginx + producer + worker + waha
```

- **Akses** lewat nginx di `http://localhost:${NGINX_PORT}` (default 3035).
- **`PUBLIC_URL`** harus alamat yang bisa dibuka penerima, karena dipakai untuk link unsubscribe dan link unduhan
  lampiran.
- **Data:** SQLite & file di volume `sender-data` (`/data`); sesi & media WAHA di `./sessions` dan `./media`.
- **Mailpit:** `docker-compose.override.yml` menambahkan network `lerd` agar producer/worker bisa menjangkau
  `lerd-mailpit`.

**WAHA** berjalan tanpa dashboard dan Swagger, dan port-nya tidak dibuka. Tambah/hapus sesi, scan QR, dan kirim tes
dilakukan dari halaman **Layanan** di UI Sender. WAHA mengirim event `message.ack` & `message` langsung ke
`http://producer:8080/webhooks/waha` (HMAC SHA-512 dengan `WAHA_WEBHOOK_SECRET`); `/webhooks/` diblokir di nginx.
Nama event/nilai ack perlu dicek ulang terhadap versi WAHA yang dipakai (sesuai PRD).

**Login UI** dibatasi 10 percobaan gagal per IP per 15 menit (IPv6 per /64). Setelah itu `429` sampai jendelanya
habis, termasuk untuk password yang benar, dan aksi `login.locked` tercatat di audit log. Login berhasil
mengosongkan hitungan. Karena kuncinya IP, pengguna di balik NAT yang sama ikut terkunci; pastikan
`TRUSTED_PROXIES` benar bila Sender ada di balik proxy, supaya semua pengguna tidak terbaca sebagai IP proxy.
Selama `ADMIN_PASS` masih bawaan (`admin`, `ganti-ini`, atau kosong), login hanya diterima dari IP lokal
(loopback/privat) dan ditolak dari internet.

### Cloudflare Tunnel

Membuka Sender ke internet lewat [Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/)
tanpa membuka port. Domain harus dikelola DNS Cloudflare (nameserver diarahkan ke Cloudflare; domain boleh dibeli di
mana saja). Token tunnel ada di Zero Trust → **Networks → Tunnels** → tunnel → **Configure** (string setelah
`--token`). Token disimpan di file tersendiri (sudah di `.gitignore`), bukan di `.env`, supaya tidak ikut masuk ke
environment kontainer aplikasi (`env_file: .env`). Di stack dev, file itu tetap terbaca di `/src` karena seluruh repo
di-mount ke producer/worker, sama seperti `.env`.

Dev dan produksi memakai **tunnel berbeda**: satu token yang jalan di dua tempat membuat Cloudflare membagi request
secara acak ke kedua stack. Profil dipilih lewat `COMPOSE_PROFILES` di `.env` (gabungkan dengan koma).

**Produksi.** Service cloudflared dan network `sender-tunnel` tidak ada di `docker-compose.yml`, supaya server yang
tidak memakai tunnel ini (termasuk yang sudah punya tunnel sendiri ke port 80) tidak terpengaruh. Tambahkan di
`docker-compose.override.yml` (lokal, tidak di-commit) pada mesin yang memakai tunnel:

```yaml
services:
  nginx:
    networks:
      main-network: {}
      tunnel: { aliases: [nginx-tunnel] }
  cloudflared:
    container_name: sender-cloudflared
    image: cloudflare/cloudflared:latest
    profiles: [tunnel]
    command: ["tunnel", "--no-autoupdate", "run"]
    env_file: [{ path: .env.cloudflared, required: true }] # TUNNEL_TOKEN=...
    depends_on: [nginx]
    restart: always
    networks: [main-network, tunnel] # main-network untuk internet; tunnel → nginx-tunnel:8000
    logging: # anchor *logging dari docker-compose.yml tidak berlaku lintas file
      driver: json-file
      options: { max-size: "10m", max-file: "3" }

networks:
  tunnel: # khusus nginx ↔ cloudflared
    name: sender-tunnel
    internal: true
    ipam:
      config: [{ subnet: "${TUNNEL_SUBNET:-10.254.254.0/28}" }]
```

Lalu isi `.env.cloudflared` (`TUNNEL_TOKEN=...`), `COMPOSE_PROFILES=tunnel`, `PUBLIC_URL=https://sender.domainanda.com`,
dan `make docker-up`. Public Hostname di dashboard: Service `HTTP` → **`nginx-tunnel:8000`**.

Port 8000 milik nginx khusus tunnel: tidak dipublish ke host, dan hanya menerima koneksi dari network `sender-tunnel`
(internal, isinya hanya nginx dan cloudflared; subnet `TUNNEL_SUBNET`, default `10.254.254.0/28`). Bila subnet itu
sudah dipakai network lain, VPN, atau LAN, `docker compose up` gagal; cek dulu dengan
`ip route | grep 10.254.` dan ganti `TUNNEL_SUBNET` bila perlu. Tanpa override ini port 8000 selalu `403`.
Kontainer lain di `main-network` mendapat `403`. Hanya di port itu `CF-Connecting-IP` dipakai sebagai IP klien, jadi
audit log dan batas login memakai IP asli; di port 80 header itu diabaikan agar tidak bisa dipalsukan.

**Dev** (`docker-compose.dev.yml`, service sudah tersedia):

| Profil | Kebutuhan | Keterangan |
|---|---|---|
| `dev-tunnel` | `.env.cloudflared-dev` (`TUNNEL_TOKEN=...`), `DEV_PUBLIC_URL=https://sender-dev.domainanda.com` | Public Hostname: Service `HTTP` → `ui:5173`. Host `DEV_PUBLIC_URL` otomatis diizinkan Vite. |
| `quick-tunnel` | tidak ada | URL acak `*.trycloudflare.com`, berganti tiap restart: `make dev-tunnel-url`. `PUBLIC_URL` tidak ikut URL itu, jadi cookie tanpa `Secure` dan link unduhan tidak bisa dibuka penerima; cukup untuk mencoba UI. |

Lewat tunnel dev, `/webhooks/*` tidak diteruskan Vite (sama seperti nginx produksi), dan IP klien diteruskan lewat
`X-Forwarded-For` (`TRUSTED_PROXIES` dev memakai nama kontainer `sender-dev-ui`, `sender-dev-cloudflared`,
`sender-dev-cloudflared-quick`, bukan nama service, karena producer juga ada di network `lerd`). Dev memakai `ADMIN_USER`/`ADMIN_PASS`
yang sama dengan produksi (satu `.env`), jadi pakai password yang kuat sebelum membukanya ke internet.
`make dev-down` dan `make docker-down` menghentikan service dari semua profil.

## Konfigurasi

Lihat `.env.example`. Variabel lampiran dan retensi ada di bagian [Lampiran file](#lampiran-file) dan
[Riwayat & retensi](#riwayat--retensi).

**Umum & keamanan**

| Variabel | Default | Keterangan |
|---|---|---|
| `SENDER_ADDR` | `:8080` | alamat listen producer |
| `SENDER_DB` | `data/sender.db` | file SQLite (docker: `/data/sender.db`) |
| `PUBLIC_URL` | `http://localhost:8080` | URL publik (unsubscribe, link unduhan) |
| `DEFAULT_COUNTRY_CODE` | `62` | nomor lokal `08xx` → `628xx` |
| `ADMIN_USER` / `ADMIN_PASS` | `admin` / `admin` | login UI |
| `SESSION_SECRET`, `UNSUBSCRIBE_SECRET`, `APIKEY_SECRET` | dev value | **wajib diganti** di produksi |
| `MAX_ATTEMPTS` | `5` | percobaan maksimum per delivery |
| `SHUTDOWN_GRACE_SEC` | `8` (compose: `60`) | waktu kiriman yang sedang berjalan untuk selesai saat worker dihentikan; harus di bawah `stop_grace_period` container |
| `MAX_RECIPIENTS` | `10000` | penerima per broadcast |
| `API_RATE_LIMIT` | `200` | request/detik per pemanggil |
| `AUDIT_TTL_DAYS` | `90` | umur audit log (`0` = selamanya) |
| `TRUSTED_PROXIES` | – (compose: `nginx`) | IP/CIDR/hostname proxy yang boleh mengisi IP klien lewat `X-Real-IP`/`X-Forwarded-For` (audit log); kosong = header diabaikan |

**Email (SMTP)**

| Variabel | Default | Keterangan |
|---|---|---|
| `SMTP_HOST` / `SMTP_PORT` | `127.0.0.1` / `1025` | server SMTP |
| `SMTP_USER` / `SMTP_PASSWORD` | – / – | login SMTP (`SMTP_PASS` lama tetap dibaca); AUTH PLAIN atau LOGIN |
| `SMTP_ENCRYPTION` | otomatis | `tls` = STARTTLS wajib (587), `ssl` = TLS langsung (465), `none` = tanpa enkripsi; kosong = 465 → ssl, selain itu STARTTLS bila ditawarkan |
| `SMTP_FROM` | `SMTP_USER`, atau `Sender <noreply@sender.test>` | pengirim; Gmail/Outlook menulis ulang/menolak From yang bukan milik akun |
| `EMAIL_RATE_PER_SEC` / `EMAIL_WORKERS` | `10` / `4` | laju & paralelisme email |
| `EMAIL_INBOX_URL` | – | link inbox (mis. Mailpit) di UI |
| `BOUNCE_WEBHOOK_SECRET` | – | token webhook bounce; kosong = `/webhooks/bounce` nonaktif |

**WhatsApp (WAHA)**

| Variabel | Default | Keterangan |
|---|---|---|
| `WAHA_URL` | – (mock) | URL WAHA (docker: `http://waha:3000`) |
| `WAHA_API_KEY` / `WAHA_WEBHOOK_SECRET` | – | API key WAHA & secret HMAC webhook |
| `WAHA_SESSION` | `default` | sesi WA bawaan |
| `WA_MIN_DELAY_SEC` / `WA_MAX_DELAY_SEC` | `3` / `8` | jeda acak antar pesan WA |
| `WA_DAILY_LIMIT` | `500` | batas WA per sesi per hari (bisa diubah dari UI, tersimpan di DB) |
| `WA_GROUP_SYNC_MIN` | `30` | interval sync grup WA per sesi (menit), `0` = hanya manual |

**Callback**

| Variabel | Default | Keterangan |
|---|---|---|
| `CALLBACK_SECRET` | – | HMAC SHA-256 untuk header `X-Sender-Signature` callback |
| `CALLBACK_MAX_ATTEMPTS` / `CALLBACK_TIMEOUT_SEC` / `CALLBACK_WORKERS` | `8` / `10` / `2` | retry, batas waktu, dan paralelisme callback |
| `CALLBACK_BLOCK_PRIVATE` | `true` | tolak callback ke IP loopback/privat/link-local/CGNAT (anti-SSRF); `false` hanya bila penerima callback memang di jaringan internal |

## API

Spesifikasi lengkap (OpenAPI 3): [`web/public/openapi.json`](web/public/openapi.json), disajikan di `/openapi.json`.
Dokumentasi interaktif (Scalar, tanpa CDN) ada di `/docs/`. Contoh di bawah memakai `BASE=http://localhost:8080`
(lokal) atau `http://localhost:3035` (docker/nginx). ID memakai UUID v4.

```bash
curl -X POST $BASE/api/v1/messages -H "X-Api-Key: $KEY" -H "Idempotency-Key: order-123" -d '{
  "channels":["wa","email"], "subject":"Pesanan {{order}} dikirim", "body":"Halo {{nama}}, {{order}} dikirim.",
  "recipients":[{"name":"Budi","phone":"0812345678","email":"budi@contoh.id","vars":{"order":"INV-123"}}]}'
```

### API key

Semua endpoint `/api/v1` memakai header `X-Api-Key`. Kelola di UI (menu **API Key**, ada tombol salin) atau lewat CLI:

```bash
sender apikey create <nama> | list | revoke <id|nama>
```

- Key baru hanya tampil sekali di CLI.
- Salinannya disimpan terenkripsi dengan `APIKEY_SECRET` (kosong = `SESSION_SECRET`) agar bisa disalin ulang dari UI,
  jadi **jangan ganti secret ini setelah dipakai**.
- Key yang dicabut langsung dihapus permanen.

### Endpoint

| Endpoint | Keterangan |
|---|---|
| `POST /api/v1/messages` | buat broadcast (`Idempotency-Key` opsional) |
| `GET /api/v1/messages[/{id}[/deliveries]]` | riwayat, detail, daftar delivery (filter `status`, `channel`) |
| `POST /api/v1/messages/{id}/cancel` | batalkan broadcast |
| `POST /api/v1/messages/{id}/retry-failed` | ulang semua delivery gagal |
| `POST /api/v1/deliveries/{id}/retry` | ulang satu delivery |
| `GET\|POST /api/v1/templates`, `GET\|PUT\|DELETE /api/v1/templates/{id\|nama}` | template |
| `POST /api/v1/preview` | render isi untuk satu penerima tanpa mengirim |
| `POST /api/v1/files`, `GET /api/v1/files/limits`, `GET\|DELETE /api/v1/files/{id}`, `GET /api/v1/files/{id}/content` | lampiran |
| `POST /api/v1/uploads`, `GET\|PATCH\|DELETE /api/v1/uploads/{id}` | unggahan bertahap (resumable) |
| `GET /api/v1/wa/groups[/{id}]`, `POST /api/v1/wa/groups/sync` | grup WA dari cache & sync manual |
| `GET /api/v1/messages/{id}/callbacks`, `POST …/callbacks/retry` | riwayat & kirim ulang callback |
| `GET\|POST /api/v1/contacts`, `GET\|PUT\|DELETE /api/v1/contacts/{id}` | kontak |
| `GET /api/v1/contacts/tags`, `POST /api/v1/contacts/bulk`, `POST …/import`, `GET …/export` | tag, aksi massal, impor/ekspor CSV |
| `GET\|POST /api/v1/optouts`, `DELETE /api/v1/optouts/{channel}/{address}` | daftar opt-out, blokir & izinkan lagi |
| `POST /webhooks/waha` | webhook WAHA (HMAC SHA-512, header `X-Webhook-Hmac`) |
| `POST /webhooks/bounce` | laporan bounce email (token `BOUNCE_WEBHOOK_SECRET`) |
| `GET\|POST /unsubscribe?t=…` | opt-out penerima |
| `GET /healthz` | health check |

## Fitur

### Template broadcast

Isi pesan yang dipakai ulang, berlaku untuk WhatsApp **dan** Email sekaligus. Kelola di menu **Template** pada UI
atau lewat API `/api/v1/templates`.

| Field | Keterangan |
|---|---|
| `name` | unik, bisa dipakai langsung sebagai `template_id` |
| `subject` | subject email (wajib) |
| `body` | isi email; juga isi WA bila `wa_body` kosong (wajib) |
| `format` | `text` atau `html` (email) |
| `wa_body` | opsional, isi khusus WhatsApp (format WA `*tebal*` `_miring_` `~coret~`) |

```bash
curl -X POST $BASE/api/v1/messages -H "X-Api-Key: $KEY" -d '{
  "template_id":"pesanan-dikirim", "channels":["wa","email"],
  "recipients":[{"name":"Budi","phone":"0812345678","email":"budi@contoh.id","vars":{"order":"INV-123"}}]}'
```

- Field `subject`/`body`/`format`/`wa_body` di request (bila diisi) menimpa isi template untuk broadcast itu saja.
- `POST /api/v1/preview` merender template/isi untuk satu penerima tanpa mengirim, dan melaporkan variabel yang kosong.
- Mengubah atau menghapus template tidak memengaruhi broadcast yang sudah dibuat (isi sudah dirender per delivery).
- Bila `format` = `html` dan `wa_body` kosong, WhatsApp otomatis menerima versi teks: `<b>` → `*tebal*`,
  `<i>` → `_miring_`, `<a href=u>t</a>` → `t (u)`, `<li>` → `• `, `<br>`/`<p>` → baris baru. Email HTML juga selalu
  membawa versi teks.

**Sesi WA per aplikasi.** `POST /api/v1/messages` juga menerima `wa_session` (opsional): nama sesi WAHA yang dipakai
mengirim WA, sehingga tiap aplikasi bisa memakai nomor WhatsApp sendiri. Kosong = sesi bawaan (`WAHA_SESSION`). Sesi
yang tidak WORKING atau sudah mencapai batas harian (`WA_DAILY_LIMIT`, dihitung per sesi) hanya menahan antreannya
sendiri.

### Grup WhatsApp & mention

Penerima WA bisa berupa grup: isi `group` (id `120363…@g.us`, akhiran boleh dihilangkan) sebagai pengganti `phone`.

- `mentions` menyebut anggota: nomor (`0812…`, `628…`), JID (`628…@c.us`, `…@lid`), atau `all` untuk semua anggota grup.
- Token `@nomor` ditaruh di `{{mention}}` bila ada di isi; bila tidak ada, token ditambahkan di akhir pesan.
- Mention juga bisa dipakai di chat pribadi.
- Pesan berlampiran yang memakai mention dikirim sebagai teks terpisah sebelum file (mention hanya lewat `sendText`).

```bash
curl -X POST $BASE/api/v1/messages -H "X-Api-Key: $KEY" -d '{
  "channels":["wa"], "wa_session":"default", "body":"Halo {{mention}}, rapat jam 9.",
  "recipients":[{"group":"120363025246125486@g.us","mentions":["all"]},
                {"name":"Budi","phone":"0812345678","mentions":["0813111222"]}]}'
```

**Cache grup per sesi.** Daftar grup (beserta anggota) disimpan di SQLite agar klien tidak memanggil WAHA setiap kali.
Worker mengambil ulang grup setiap sesi yang WORKING tiap `WA_GROUP_SYNC_MIN` menit (default 30, `0` = hanya manual).
Bila sync gagal, cache lama tetap dipakai dan error-nya ditampilkan. Bila WhatsApp menolak dengan `rate-overlimit` (429), sync manual
maupun berkala untuk sesi itu ditunda 15 menit (berlipat dua bila masih ditolak, maks. 2 jam); sync manual selama
jeda dibalas 429 dengan `Retry-After`. `mentions: ["all"]` memakai anggota dari cache ini.

| Endpoint | Keterangan |
|---|---|
| `GET /api/v1/wa/groups?session=&q=` | daftar grup & komunitas dari cache (tanpa anggota) + status sync terakhir |
| `GET /api/v1/wa/groups/{id}?session=` | detail grup beserta anggota (id untuk mention, nomor, admin) |
| `POST /api/v1/wa/groups/sync?session=` | sync sekarang dari WAHA (maks. sekali per 15 detik per sesi) |

`session` kosong = sesi bawaan.

**Di UI**, menu **Grup WA** menampilkan grup & anggota, sync manual, dan tombol **Kirim** yang membuka form broadcast
dengan grup terisi. Di form broadcast, kolom nomor menerima id grup dan `mention=0812…;0813…` atau `mention=all`.
Dalam mode mock (`WAHA_URL` kosong) tersedia beberapa grup dan satu komunitas contoh.

**Komunitas.** Item daftar grup membawa:

- `community: true` untuk komunitas (grup induk);
- `parent_id`/`parent_name` untuk grup yang tergabung di komunitas;
- `announcement: true` untuk grup pengumuman komunitas.

Status sync memuat `count` (semua item) dan `communities`. WhatsApp tidak menerima pesan ke komunitas itu sendiri, jadi
API menolak `group` berisi id komunitas (400) dan menyebut id grup pengumumannya. Kirim ke grup pengumuman untuk
menjangkau semua anggota komunitas. Pesan "stop" yang dikirim di grup tidak dihitung sebagai opt-out.

### Lampiran file

Unggah dulu, lalu kirim id-nya di `attachments`. Di UI, pakai bagian **Lampiran** pada form broadcast (drag & drop).

```bash
# multipart
curl -H "X-Api-Key: $KEY" -F file=@laporan.pdf $BASE/api/v1/files          # → {"id":"…", ...}
# atau body mentah (lebih hemat untuk file besar)
curl -H "X-Api-Key: $KEY" --data-binary @video.mp4 "$BASE/api/v1/files?name=video.mp4"

curl -X POST $BASE/api/v1/messages -H "X-Api-Key: $KEY" -d '{
  "channels":["wa","email"], "subject":"Laporan", "body":"Halo {{nama}}, terlampir laporan.",
  "attachments":["<id-file>"], "recipients":[{"name":"Budi","phone":"0812345678","email":"budi@contoh.id"}]}'
```

**WhatsApp**

- Teks menjadi caption file pertama; bila lebih dari 1024 karakter, teks dikirim terpisah lebih dulu.
- Foto JPG/PNG ≤ 16 MB tampil sebagai gambar, file lain sebagai dokumen.
- WAHA mengunduh file dari producer lewat URL bertanda tangan (`FILE_BASE_URL`), jadi file besar tidak lewat
  JSON/base64.
- Bila percobaan gagal di tengah, retry melanjutkan dari bagian yang belum terkirim (`parts_sent`).
- File di atas `WA_MAX_FILE_MB` tidak diunggah ke WhatsApp, tapi ditulis sebagai link unduhan bertanda tangan di isi
  pesan (`📎 Unduh lampiran: nama (ukuran) + link`), berlaku `FILE_LINK_DAYS` hari. Berguna bila jaringan server
  memutus upload besar ke server media WhatsApp, atau untuk file di atas batas WhatsApp.

> [!IMPORTANT]
> **Batas waktu kirim file WA.** Bila WAHA tidak menyelesaikan `sendFile` dalam batas waktu, delivery langsung
> ditandai **gagal** dan tidak di-retry otomatis, karena status sebenarnya tidak diketahui dan retry bisa membuat file
> terkirim dobel. Cek chat penerima, lalu kirim ulang manual (Retry) bila memang belum masuk. WAHA yang macet perlu
> di-restart.

**Email:** dilampirkan sebagai `multipart/mixed`, ditulis streaming ke koneksi SMTP (tidak ditampung di memori).

**File besar & koneksi tidak stabil**

- Unggahan di-stream ke disk (nginx tanpa buffer), unduhan mendukung `Range`, dan batas waktu kirim & klaim antrean
  menyesuaikan ukuran lampiran. File dengan isi sama disimpan sekali (sha256).
- Unggahan yang terputus tidak pernah tersimpan setengah (ditolak & dibuang). Header opsional `X-Content-SHA256`
  membuat server memverifikasi isi.
- Untuk file besar atau jaringan jelek, pakai **unggahan bertahap** `/api/v1/uploads` (UI memakainya otomatis). File
  dikirim per potongan dengan checksum; bila putus, cukup tanya `GET /api/v1/uploads/{id}` lalu lanjut dari `offset`.
  Lihat contoh di bawah dan `/docs`.

```bash
# unggahan bertahap (resumable): potongan 8 MB, bisa dilanjutkan bila putus
ID=$(curl -s -H "X-Api-Key: $KEY" -H 'Content-Type: application/json' $BASE/api/v1/uploads \
  -d "{\"name\":\"video.mp4\",\"size\":$(stat -c%s video.mp4),\"sha256\":\"$(sha256sum video.mp4 | cut -d' ' -f1)\"}" | jq -r .id)
OFF=0                                  # setelah putus: OFF=$(curl -s -H "X-Api-Key: $KEY" $BASE/api/v1/uploads/$ID | jq .offset)
while :; do
  R=$(tail -c +$((OFF+1)) video.mp4 | head -c 8388608 | curl -s -X PATCH -H "X-Api-Key: $KEY" \
      -H "Upload-Offset: $OFF" --data-binary @- $BASE/api/v1/uploads/$ID)
  [ "$(echo "$R" | jq .complete)" = true ] && { echo "$R" | jq -r .file.id; break; }   # → id untuk attachments
  OFF=$(echo "$R" | jq '.offset // .details.offset')
done
```

| Variabel | Default | Keterangan |
|---|---|---|
| `FILE_MAX_MB` | 100 | batas per file unggahan |
| `MAX_ATTACHMENTS` | 10 | lampiran per broadcast |
| `WA_MAX_FILE_MB` | 100 (`.env.example`: 5) | batas per file untuk WhatsApp |
| `WA_FILE_AS_LINK` | true | file di atas `WA_MAX_FILE_MB` dikirim ke WA sebagai link unduhan di isi pesan (`false` = ditolak) |
| `FILE_LINK_DAYS` | 30 | masa berlaku link unduhan (memakai `PUBLIC_URL`, jadi harus alamat yang bisa dibuka penerima) |
| `EMAIL_MAX_ATTACH_MB` | 18 | total lampiran per email (setelah base64 ±24 MB) |
| `FILE_TTL_HOURS` | 24 | file yang tidak dipakai broadcast dihapus setelah ini |
| `FILES_DIR` | `<folder db>/files` | lokasi isi file |
| `FILE_BASE_URL` | `PUBLIC_URL` | URL producer yang dijangkau WAHA (docker: `http://producer:8080`) |

### Kontak, tag & impor CSV

Buku kontak (menu **Kontak**) menyimpan nama, nomor, email, variabel (`vars`), dan tag. Nomor/email unik per kontak.

Broadcast ke kontak memakai field `contacts`:

- Bisa digabung dengan `recipients` tanpa duplikat; total tetap dibatasi `MAX_RECIPIENTS`.
- Nama, nomor, email, dan variabel kontak dipakai untuk render.
- Alamat yang opt-out dilewati.
- `contact_id` tercatat di delivery.

```bash
curl -X POST $BASE/api/v1/messages -H "X-Api-Key: $KEY" -d '{
  "channels":["wa","email"], "subject":"Promo {{nama}}", "body":"Halo {{nama}}, kode {{kode}}.",
  "contacts":{"tags":["pelanggan","vip"], "match":"all"}}'      # match: any (bawaan) | all; atau "ids":[…]

# impor CSV: header wajib; nama/nomor/email/tags dikenali, kolom lain jadi variabel. Pemisah , atau ;
curl -X POST "$BASE/api/v1/contacts/import?tags=promo-des" -H "X-Api-Key: $KEY" -H 'Content-Type: text/csv' \
  --data-binary $'nama,nomor,email,tags,kode\nBudi,0812345678,budi@contoh.id,pelanggan|vip,A1\n'
```

**Impor** memperbarui kontak yang sudah ada (cocok nomor lalu email): field yang diisi menimpa, variabel digabung, tag
ditambah. Baris tidak valid dilewati dan dilaporkan per baris (`?dry_run=true` = periksa saja).
**Ekspor** `GET /api/v1/contacts/export?tag=…` menghasilkan CSV yang bisa diimpor ulang.

**Impor CSV langsung di form broadcast.** Tanpa menyimpan kontak, form **Buat broadcast** bisa mengimpor CSV penerima
(tombol **Impor CSV** atau seret file ke kotak penerima). File dibaca di browser: header `nama`/`nomor`/`email` (juga
`grup`, `mention`) dikenali, kolom lain menjadi variabel, lalu barisnya dimasukkan ke kotak penerima untuk diperiksa
dan diedit sebelum dikirim.

### Callback status (`callback_url`)

Isi `callback_url` (http/https) di `POST /api/v1/messages`; worker mengirim `POST` JSON setiap status berubah.

**Event**

- Per delivery: `delivery.sent|delivered|read|failed|skipped|bounced`.
- Status akhir broadcast (dengan `counts`): `message.completed|partial|cancelled`.

**Header**

- `X-Sender-Event`
- `X-Sender-Callback-Id` (unik, untuk dedupe)
- `X-Sender-Timestamp`
- `X-Sender-Signature: sha256=hex(HMAC-SHA256(secret, timestamp + "." + body))`, bila `CALLBACK_SECRET` diisi

```python
# verifikasi di sisi klien
sig = "sha256=" + hmac.new(SECRET, ts.encode() + b"." + body, hashlib.sha256).hexdigest()
ok = hmac.compare_digest(sig, request.headers["X-Sender-Signature"])
```

**Retry & urutan**

- Balasan 2xx = sukses. Selain itu di-retry (10 dtk, 20 dtk, … maks 1 jam) sampai `CALLBACK_MAX_ATTEMPTS`.
- `410` langsung berhenti; redirect tidak diikuti.
- Event satu broadcast dikirim berurutan sesuai waktu dibuat: event berikutnya menunggu yang sebelumnya sukses atau
  gagal permanen. Broadcast berbeda dikirim paralel.
- Event yang gagal permanen lalu dikirim ulang manual bisa datang terlambat, jadi tetap bandingkan `timestamp`.
- Riwayat per broadcast ada di `GET /api/v1/messages/{id}/callbacks` dan di halaman detail broadcast (tombol kirim
  ulang yang gagal).

**Keamanan.** Callback ke alamat loopback/privat ditolak secara default (`CALLBACK_BLOCK_PRIVATE=true`), supaya
pemegang API key tidak bisa memakai worker untuk menjangkau layanan internal (WAHA, jaringan docker).

### Bounce email

**Langsung saat kirim.** Bila server penerima menolak alamat di `RCPT TO` (550/551/553 atau status `5.1.x`, bukan
kebijakan/spam `5.7.x`), delivery menjadi `failed` dengan `bounce: hard`.

**Asinkron (DSN)** lewat `POST /webhooks/bounce`:

- Autentikasi: header `X-Webhook-Token: $BOUNCE_WEBHOOK_SECRET`, atau `Authorization: Bearer …`, atau Basic auth
  dengan password = token. `?token=` tidak diterima karena tercatat di access log.
- Body: JSON `{"email","type":"hard|soft","reason","message_id"}` (atau array), atau email bounce mentah
  (`multipart/report`), mis. dari mailbox Return-Path lewat pipe:

  ```bash
  curl -s -H "X-Webhook-Token: $T" -H 'Content-Type: message/rfc822' --data-binary @- http://producer:8080/webhooks/bounce
  ```

- Delivery dicocokkan lewat Message-ID, atau email terbaru ke alamat itu dalam 30 hari.
- Di docker `/webhooks/` diblokir nginx, jadi panggil producer dari jaringan internal.

**Akibatnya:** hard bounce membuat alamat otomatis masuk opt-out (`reason: bounce`), antrean ke alamat itu dilewati,
dan callback `delivery.bounced` dikirim. Soft bounce hanya dicatat.

Daftar & hapus opt-out ada di menu **Kontak → Opt-out** atau `/api/v1/optouts` (alasan: `unsubscribe`, `stop`,
`bounce`, `manual`).

### Audit log

Menu **Audit** (khusus operator UI, `GET /api/ui/audit`) mencatat siapa melakukan apa:

- login (berhasil/gagal);
- buat/batal/retry broadcast, template, API key (buat/cabut/salin);
- kontak & impor, opt-out (manual, unsubscribe, STOP, bounce);
- pengaturan, sesi WAHA, tes kirim, dan sync grup.

Tiap entri menyimpan sumber (UI/API/publik/sistem), target, detail, dan IP. IP dari `X-Real-IP`/`X-Forwarded-For`
hanya dipercaya dari proxy di `TRUSTED_PROXIES`. Entri disimpan `AUDIT_TTL_DAYS` hari (default 90).

### Riwayat & retensi

`GET /api/v1/messages` mengembalikan 25 broadcast per halaman (`limit` maks 200, `offset`), dengan filter:

| Parameter | Contoh | Keterangan |
|---|---|---|
| `status` | `completed,partial` | satu/lebih: `scheduled`, `processing`, `completed`, `partial`, `cancelled` |
| `from` / `to` | `2026-12-01` atau `2026-12-01T00:00:00+07:00` | rentang waktu dibuat; `to` berupa tanggal = sampai akhir hari itu |

Respons berisi `items`, `total` (sesuai filter), `status_counts` (jumlah per status dalam rentang waktu yang sama),
dan `retention_days`. Di UI (Riwayat) tersedia chip status, pilihan rentang (hari ini / 7 / 30 hari / tanggal khusus),
dan pagination bernomor; filter tersimpan di URL.

**Worker retensi** menghapus broadcast yang sudah selesai (`completed`/`partial`/`cancelled`) dan lebih tua dari
`MESSAGE_TTL_DAYS`, beserta delivery, event, dan lampirannya. Hapus berjalan per batch 500. Broadcast
terjadwal/diproses tidak pernah dihapus. Link unduhan lampiran WA (`FILE_LINK_DAYS`) otomatis dibatasi maksimal
`MESSAGE_TTL_DAYS`.

| Variabel | Default | Keterangan |
|---|---|---|
| `MESSAGE_TTL_DAYS` | 7 | umur broadcast selesai sebelum dihapus (`0` = simpan selamanya) |
| `RETENTION_INTERVAL_MIN` | 60 | interval worker retensi (menit) |

## UI admin

| Menu | Isi |
|---|---|
| **Layanan** | dashboard statistik, status antrean, card Email (tes kirim) & WhatsApp (card per sesi: QR, tes kirim, batas harian, jumlah grup & komunitas) |
| **Riwayat** | daftar broadcast + filter, detail per delivery, cancel/retry |
| **Kontak** | buku kontak + filter tag, impor/ekspor CSV, aksi massal, kirim ke tag; tab **Opt-out** |
| **Audit** | audit log dengan filter aksi/sumber dan pencarian |
| **Grup WA** | komunitas & grup per sesi (card terpisah) dari cache, sync manual, anggota, pilih anggota untuk mention lalu kirim; komunitas dikirimi lewat grup pengumumannya |
| **Template** | kelola template WA & email |
| **API Key** | buat, salin, cabut API key |
| **API Docs** | `/docs/` (Scalar) |
| **Buat broadcast** | form broadcast: penerima (nomor/email/grup, mention, dari tag kontak, impor CSV), template, preview, lampiran |

## Database

Skema ada di `internal/store/migrations/NNNN_*.sql` dan dijalankan otomatis saat start. Perubahan skema = tambah file
baru (jangan ubah file lama); versi yang sudah diterapkan tercatat di tabel `schema_migrations`.

## Kontribusi

Kontribusi diterima. Baca [CONTRIBUTING.md](CONTRIBUTING.md) untuk setup, aturan kode, dan alur pull request.
Celah keamanan dilaporkan secara privat sesuai [SECURITY.md](SECURITY.md).

## Lisensi

Dirilis di bawah [Apache License 2.0](LICENSE). Lihat juga [NOTICE](NOTICE).
