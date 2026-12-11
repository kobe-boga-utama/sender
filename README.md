# Sender — Broadcast Notification WA & Email

Implementasi PRD (MVP, FR-01…FR-12 + opt-out, cancel, retry dari fase 2). Go + SQLite (WAL) + Svelte/Tailwind.

## Jalankan (lokal)

```bash
make build
WA_MIN_DELAY_SEC=0 WA_MAX_DELAY_SEC=0 ./bin/sender     # producer + worker + UI di :8080
```
- UI: http://localhost:10000 (port dari `.env`) (login default `admin` / `admin`, ganti via `ADMIN_USER`/`ADMIN_PASS`)
- Email → **Mailpit lerd** (`127.0.0.1:1025`); lihat hasil di http://localhost:8025
- `WAHA_URL` kosong ⇒ WA memakai **mock** (nomor berakhiran `0000` gagal permanen, `9999` gagal sementara → uji retry; ack delivered/read disimulasikan).
- API key pertama dicetak di log saat start. Kelola di web UI (menu **API Key**, ada tombol salin; key disimpan terenkripsi dengan `APIKEY_SECRET` — jangan ganti secret ini) atau CLI:
  - `make docker-apikey NAME=crm` · `make docker-apikey-list` · `make docker-apikey-revoke KEY=crm` (KEY = nama atau id; key yang dicabut langsung dihapus permanen)
  - lokal: `make apikey NAME=…` / `apikey-list` / `apikey-revoke KEY=…`, atau `sender apikey create|list|revoke`
- Kosongkan semua message & antrean (API key & opt-out tetap): `make reset` (lokal) / `make docker-reset` (stack docker)
- Skema DB ada di `internal/store/migrations/NNNN_*.sql`; perubahan skema = tambah file baru, versi tercatat di tabel `schema_migrations`
- Spesifikasi API (OpenAPI 3): [`web/public/openapi.json`](web/public/openapi.json), disajikan di `/openapi.json`; dokumentasi interaktif (Scalar, tanpa CDN) di `/docs/`
- Mode terpisah: `sender producer` dan `sender worker` (SQLite sama, satu host).
- Dev UI: `cd web && npm run dev` (proxy ke :8080).

## API
```bash
curl -X POST localhost:8080/api/v1/messages -H "X-Api-Key: $KEY" -H "Idempotency-Key: order-123" -d '{
  "channels":["wa","email"], "subject":"Pesanan {{order}} dikirim", "body":"Halo {{nama}}, {{order}} dikirim.",
  "recipients":[{"name":"Budi","phone":"0812345678","email":"budi@contoh.id","vars":{"order":"INV-123"}}]}'
```
`GET /api/v1/messages[/{id}[/deliveries]]`, `POST /api/v1/messages/{id}/cancel`, `POST /api/v1/messages/{id}/retry-failed`,
`POST /api/v1/deliveries/{id}/retry`, `POST /webhooks/waha` (HMAC SHA-512), `GET /unsubscribe?t=…`, `GET /healthz`.

### Template broadcast
Isi pesan yang dipakai ulang, berlaku untuk WhatsApp **dan** Email sekaligus. Kelola di menu **Template** pada UI
atau lewat API `GET|POST /api/v1/templates`, `GET|PUT|DELETE /api/v1/templates/{id|nama}`.

| Field | Keterangan |
|---|---|
| `name` | unik, bisa dipakai langsung sebagai `template_id` |
| `subject` | subject email (wajib) |
| `body` | isi email; juga isi WA bila `wa_body` kosong (wajib) |
| `format` | `text` atau `html` (email) |
| `wa_body` | opsional, isi khusus WhatsApp (format WA `*tebal*` `_miring_` `~coret~`) |

Request `POST /api/v1/messages` juga menerima `wa_session` (opsional): nama sesi WAHA yang dipakai mengirim WA, sehingga tiap aplikasi
bisa memakai nomor WhatsApp sendiri. Kosong = sesi bawaan (`WAHA_SESSION`). Sesi yang tidak WORKING atau sudah mencapai batas harian (`WA_DAILY_LIMIT`, dihitung per sesi) hanya menahan antreannya sendiri.

Bila `format` = `html` dan `wa_body` kosong, WhatsApp otomatis menerima versi teks: `<b>` → `*tebal*`, `<i>` → `_miring_`,
`<a href=u>t</a>` → `t (u)`, `<li>` → `• `, `<br>`/`<p>` → baris baru. Email HTML juga selalu membawa versi teks.

```bash
curl -X POST localhost:8080/api/v1/messages -H "X-Api-Key: $KEY" -d '{
  "template_id":"pesanan-dikirim", "channels":["wa","email"],
  "recipients":[{"name":"Budi","phone":"0812345678","email":"budi@contoh.id","vars":{"order":"INV-123"}}]}'
```
Field `subject`/`body`/`format`/`wa_body` di request (bila diisi) menimpa isi template untuk broadcast itu saja.
`POST /api/v1/preview` merender template/isi untuk satu penerima tanpa mengirim (juga melaporkan variabel yang kosong).
Mengubah atau menghapus template tidak memengaruhi broadcast yang sudah dibuat (isi sudah dirender per delivery).

### Grup WhatsApp & mention
Penerima WA bisa berupa grup: isi `group` (id `120363…@g.us`, akhiran boleh dihilangkan) sebagai pengganti `phone`.
`mentions` menyebut anggota: nomor (`0812…`, `628…`), JID (`628…@c.us`, `…@lid`), atau `all` untuk semua anggota grup.
Token `@nomor` ditaruh di `{{mention}}` bila ada di isi, selain itu ditambahkan di akhir pesan. Mention juga bisa dipakai
di chat pribadi. Pesan berlampiran yang memakai mention dikirim sebagai teks terpisah sebelum file (mention hanya lewat `sendText`).

```bash
curl -X POST $BASE/api/v1/messages -H "X-Api-Key: $KEY" -d '{
  "channels":["wa"], "wa_session":"default", "body":"Halo {{mention}}, rapat jam 9.",
  "recipients":[{"group":"120363025246125486@g.us","mentions":["all"]},
                {"name":"Budi","phone":"0812345678","mentions":["0813111222"]}]}'
```

**Cache grup per sesi.** Daftar grup (beserta anggota) disimpan di SQLite agar klien tidak memanggil WAHA setiap kali:
worker mengambil ulang grup setiap sesi yang WORKING tiap `WA_GROUP_SYNC_MIN` menit (default **5**, `0` = hanya manual).
Bila sync gagal, cache lama tetap dipakai dan error-nya ditampilkan. `mentions: ["all"]` memakai anggota dari cache ini.

| Endpoint | Keterangan |
|---|---|
| `GET /api/v1/wa/groups?session=&q=` | daftar grup dari cache (tanpa anggota) + status sync terakhir |
| `GET /api/v1/wa/groups/{id}?session=` | detail grup beserta anggota (id untuk mention, nomor, admin) |
| `POST /api/v1/wa/groups/sync?session=` | sync sekarang dari WAHA (maks. sekali per 15 detik per sesi) |

`session` kosong = sesi bawaan. Di UI: menu **Grup WA** untuk melihat grup & anggota, sync manual, dan tombol **Kirim**
yang membuka form broadcast dengan grup terisi. Di form broadcast, kolom nomor menerima id grup dan
`mention=0812…;0813…` atau `mention=all`. Dalam mode mock (`WAHA_URL` kosong) tersedia dua grup contoh.
Pesan "stop" yang dikirim di grup tidak dihitung sebagai opt-out.

### Lampiran file
Unggah dulu, lalu kirim id-nya di `attachments` (di UI: bagian **Lampiran** pada form broadcast, drag & drop).

```bash
# multipart
curl -H "X-Api-Key: $KEY" -F file=@laporan.pdf localhost:10000/api/v1/files          # → {"id":"01J…", ...}
# atau body mentah (lebih hemat untuk file besar)
curl -H "X-Api-Key: $KEY" --data-binary @video.mp4 "localhost:10000/api/v1/files?name=video.mp4"

curl -X POST localhost:10000/api/v1/messages -H "X-Api-Key: $KEY" -d '{
  "channels":["wa","email"], "subject":"Laporan", "body":"Halo {{nama}}, terlampir laporan.",
  "attachments":["01J…"], "recipients":[{"name":"Budi","phone":"0812345678","email":"budi@contoh.id"}]}'
```

- **WhatsApp:** teks menjadi caption file pertama (> 1024 karakter: dikirim terpisah lebih dulu). Foto JPG/PNG ≤ 16 MB
  tampil sebagai gambar, file lain sebagai dokumen. WAHA mengunduh file dari producer lewat URL bertanda tangan
  (`FILE_BASE_URL`), jadi file besar tidak lewat JSON/base64. Bila percobaan gagal di tengah, retry melanjutkan dari
  bagian yang belum terkirim (`parts_sent`), tanpa mengirim ulang yang sudah masuk.
- **File di atas batas WhatsApp** (`WA_MAX_FILE_MB`) tidak diunggah ke WhatsApp, tapi ditulis sebagai link unduhan
  bertanda tangan di isi pesan (`📎 Unduh lampiran: nama (ukuran) + link`), berlaku `FILE_LINK_DAYS` hari. Berguna bila
  jaringan server memutus upload besar ke server media WhatsApp, atau untuk file di atas batas WhatsApp.
- **Batas waktu kirim file WA:** bila WAHA tidak menyelesaikan `sendFile` dalam batas waktu, delivery langsung ditandai
  **gagal** (tidak di-retry otomatis), karena status sebenarnya tidak diketahui dan retry bisa membuat file terkirim dobel.
  Cek chat penerima, lalu kirim ulang manual (Retry) bila memang belum masuk. WAHA yang macet perlu di-restart.
- **Email:** dilampirkan sebagai `multipart/mixed`, ditulis streaming ke koneksi SMTP (tidak ditampung di memori).
- **Koneksi tidak stabil:** unggahan yang terputus tidak pernah tersimpan setengah (ditolak & dibuang). Header opsional
  `X-Content-SHA256` membuat server memverifikasi isi. Untuk file besar / jaringan jelek pakai **unggahan bertahap**
  `/api/v1/uploads` (UI memakainya otomatis): file dikirim per potongan dengan checksum, bila putus cukup tanya
  `GET /api/v1/uploads/{id}` lalu lanjut dari `offset` — tidak dari nol. Lihat contoh di bawah dan `/docs`.
- **File besar:** unggahan di-stream ke disk (nginx tanpa buffer), unduhan mendukung `Range`, batas waktu kirim &
  klaim antrean menyesuaikan ukuran lampiran. File dengan isi sama disimpan sekali (sha256).

```bash
# unggahan bertahap (resumable): potongan 8 MB, bisa dilanjutkan bila putus
ID=$(curl -s -H "X-Api-Key: $KEY" -H 'Content-Type: application/json' localhost:10000/api/v1/uploads \
  -d "{\"name\":\"video.mp4\",\"size\":$(stat -c%s video.mp4),\"sha256\":\"$(sha256sum video.mp4 | cut -d' ' -f1)\"}" | jq -r .id)
OFF=0                                  # setelah putus: OFF=$(curl -s -H "X-Api-Key: $KEY" localhost:10000/api/v1/uploads/$ID | jq .offset)
while :; do
  R=$(tail -c +$((OFF+1)) video.mp4 | head -c 8388608 | curl -s -X PATCH -H "X-Api-Key: $KEY" \
      -H "Upload-Offset: $OFF" --data-binary @- localhost:10000/api/v1/uploads/$ID)
  [ "$(echo "$R" | jq .complete)" = true ] && { echo "$R" | jq -r .file.id; break; }   # → id untuk attachments
  OFF=$(echo "$R" | jq '.offset // .details.offset')
done
```

| Variabel | Default | Keterangan |
|---|---|---|
| `FILE_MAX_MB` | 100 | batas per file unggahan |
| `MAX_ATTACHMENTS` | 10 | lampiran per broadcast |
| `WA_MAX_FILE_MB` | 100 | batas per file untuk WhatsApp |
| `WA_FILE_AS_LINK` | true | file di atas `WA_MAX_FILE_MB` dikirim ke WA sebagai link unduhan di isi pesan (`false` = ditolak) |
| `FILE_LINK_DAYS` | 30 | masa berlaku link unduhan (memakai `PUBLIC_URL`, jadi harus alamat yang bisa dibuka penerima) |
| `EMAIL_MAX_ATTACH_MB` | 18 | total lampiran per email (setelah base64 ±24 MB) |
| `FILE_TTL_HOURS` | 24 | file yang tidak dipakai broadcast dihapus setelah ini |
| `FILES_DIR` | `<folder db>/files` | lokasi isi file |
| `FILE_BASE_URL` | `PUBLIC_URL` | URL producer yang dijangkau WAHA (docker: `http://producer:8080`) |

### Riwayat & retensi
`GET /api/v1/messages` mengembalikan 25 broadcast per halaman (`limit` maks 200, `offset`), dengan filter:

| Parameter | Contoh | Keterangan |
|---|---|---|
| `status` | `completed,partial` | satu/lebih: `scheduled`, `processing`, `completed`, `partial`, `cancelled` |
| `from` / `to` | `2026-12-01` atau `2026-12-01T00:00:00+07:00` | rentang waktu dibuat; `to` berupa tanggal = sampai akhir hari itu |

Respons: `items`, `total` (sesuai filter), `status_counts` (jumlah per status dalam rentang waktu yang sama),
`retention_days`. Di UI (Riwayat): chip status, pilihan rentang (hari ini / 7 / 30 hari / tanggal khusus),
pagination bernomor; filter tersimpan di URL.

**Worker retensi** menghapus broadcast yang sudah selesai (`completed`/`partial`/`cancelled`) dan lebih tua dari
`MESSAGE_TTL_DAYS` (default **7**, `0` = simpan selamanya) beserta delivery, event, dan lampirannya; berjalan tiap
`RETENTION_INTERVAL_MIN` menit (default 60), per batch 500. Broadcast terjadwal/diproses tidak pernah dihapus.
Link unduhan lampiran WA (`FILE_LINK_DAYS`) otomatis dibatasi maksimal `MESSAGE_TTL_DAYS`.

## WAHA sungguhan
Set `WAHA_URL`, `WAHA_API_KEY`, `WAHA_WEBHOOK_SECRET`; WAHA mengirim event `message.ack` dan `message` ke `/webhooks/waha`.
`docker compose up` (lihat `docker-compose.yml`, `deploy/nginx.conf`). Dashboard dan Swagger WAHA dimatikan serta port WAHA tidak dibuka; tambah/hapus sesi dan scan QR dilakukan dari halaman Layanan di UI Sender.
Nama event/nilai ack perlu dicek ulang terhadap versi WAHA yang dipakai (sesuai PRD).

## Belum dicakup
Kontak/tag/CSV, `callback_url`, bounce, audit log (fase 2–3).
