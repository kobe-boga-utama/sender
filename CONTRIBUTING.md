# Berkontribusi ke Sender

Terima kasih sudah mau membantu. Dokumen ini menjelaskan cara menyiapkan lingkungan dan aturan yang perlu diikuti
agar perubahan mudah ditinjau.

## Sebelum mulai

- Untuk bug, buka issue berisi langkah reproduksi, perilaku yang diharapkan, dan yang terjadi.
- Untuk fitur atau perubahan besar, diskusikan dulu lewat issue sebelum menulis kode.
- Celah keamanan **jangan** dilaporkan lewat issue; lihat [SECURITY.md](SECURITY.md).

## Menyiapkan lingkungan

Butuh Go 1.27+ dan Node 22+.

```bash
cp .env.example .env
make dev                      # stack dev di kontainer + hot reload → http://localhost:5173
                              # terpisah dari produksi (docker-compose.dev.yml); hentikan dengan make dev-down
```

Kosongkan `WAHA_URL` di `.env` untuk mode mock WhatsApp (tanpa WAHA, pesan tidak benar-benar terkirim).
Email lokal bisa diarahkan ke Mailpit (`SMTP_HOST=127.0.0.1`, `SMTP_PORT=1025`, `SMTP_ENCRYPTION=none`).

## Aturan kode

- **UI di-embed ke binary.** Setelah mengubah `web/ui/*`, jalankan `cd web && npm run build` sebelum `go build`,
  dan sertakan `web/dist` yang ikut berubah.
- **Migrasi database:** tambah file baru `internal/store/migrations/NNNN_*.sql`; jangan pernah mengubah migrasi
  yang sudah dirilis.
- Format Go dengan `gofmt`; pastikan `go vet ./...` bersih.
- Teks UI dan pesan error berbahasa Indonesia, mengikuti gaya yang sudah ada.
- Jangan commit secret, `.env`, database, atau data sesi WAHA.

## Test

```bash
go vet ./...
go test ./internal/... ./cmd/...
```

Tambahkan test untuk perilaku baru atau bug yang diperbaiki. Untuk integrasi luar (WAHA, SMTP), gunakan server palsu
`httptest`/fake seperti di `internal/provider/*_test.go`, bukan layanan sungguhan.

## Commit & pull request

- Pesan commit mengikuti gaya [Conventional Commits](https://www.conventionalcommits.org/):
  `feat(ui): …`, `fix(wa): …`, `docs: …`, `chore: …`.
- Satu PR untuk satu topik. Jelaskan apa yang berubah, alasannya, dan cara mengujinya; sertakan screenshot untuk
  perubahan UI.
- PR ditujukan ke branch `main` dan harus lolos test.

## Lisensi

Dengan mengirim kontribusi, Anda setuju kontribusi tersebut dilisensikan di bawah
[Apache License 2.0](LICENSE), sesuai pasal 5 lisensi tersebut.
