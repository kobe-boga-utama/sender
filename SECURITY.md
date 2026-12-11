# Kebijakan Keamanan

## Melaporkan celah keamanan

**Jangan laporkan celah keamanan lewat issue publik.**

Gunakan fitur **Report a vulnerability** di tab **Security** repositori ini (GitHub private vulnerability
reporting). Laporan hanya terlihat oleh maintainer.

Sertakan bila memungkinkan:

- versi atau commit yang terdampak;
- langkah reproduksi atau proof of concept;
- dampak yang Anda perkirakan (mis. kebocoran API key, bypass login, pengiriman pesan tanpa izin).

Kami berusaha membalas dalam 7 hari kerja dan akan mengabari perkembangan perbaikannya. Mohon beri waktu
perbaikan sebelum mempublikasikan detail celah.

## Versi yang didukung

Perbaikan keamanan hanya dibuat untuk branch `main` terbaru.

## Cakupan

Termasuk dalam cakupan:

- autentikasi UI dan API key (`/api/ui/*`, `/api/v1/*`);
- verifikasi webhook WAHA (HMAC `WAHA_WEBHOOK_SECRET`);
- URL unduhan lampiran bertanda tangan dan link unsubscribe;
- penyimpanan secret (API key terenkripsi, kredensial SMTP).

Di luar cakupan:

- celah pada WAHA, WhatsApp, atau server SMTP pihak ketiga (laporkan ke proyek masing-masing);
- pemblokiran nomor WhatsApp akibat pola pengiriman;
- instalasi yang masih memakai kredensial bawaan atau secret contoh dari `.env.example`.

## Checklist hardening untuk instalasi

- Ganti `ADMIN_USER`/`ADMIN_PASS` (bawaan `admin`/`admin`) sebelum dapat diakses dari jaringan.
- Isi semua secret di `.env` dengan nilai acak yang panjang; jangan pakai nilai dari `.env.example`.
- Jalankan di belakang HTTPS (nginx/reverse proxy) dan jangan buka port WAHA ke publik.
- Jangan commit `.env`, database SQLite, atau folder `sessions/` WAHA.
