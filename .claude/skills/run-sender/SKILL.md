---
name: run-sender
description: Build, run, start, dan screenshot aplikasi Sender (Go producer+worker, UI Svelte) di Linux headless. Pakai saat diminta menjalankan app, melihat dashboard/UI, atau memverifikasi perubahan API/UI Sender di aplikasi nyata.
---

Sender = server Go (API + worker antrean + UI Svelte yang di-embed dari `web/dist`). Agent mengemudikannya dengan `curl` (API) dan `driver.mjs` (Playwright headless, login lalu screenshot). Path relatif terhadap root repo.

## Prasyarat
- Go, Node/npm (sudah ada). Chromium Playwright ada di `~/.cache/ms-playwright`, tapi `chrome-headless-shell` butuh `libasound.so.2`. Tanpa root, ekstrak ke scratchpad:
```bash
S=<scratchpad>; mkdir -p $S/alsa && cd $S/alsa && apt-get download libasound2t64 && dpkg -x *.deb ex
```
- Driver: `mkdir -p $S/pw && cd $S/pw && npm init -y && npm i playwright-core`

## Build
UI harus dibuild SEBELUM Go (di-embed ke binary):
```bash
(cd web && npm install && npm run build) && go build -o $S/run/sender ./cmd/sender
```

## Run (jalur agent)
Pakai DB sementara (jangan `data/sender.db`). SMTP diarahkan ke port tertutup supaya email menumpuk (ada data retry untuk dashboard antrean); WA berjalan mode mock karena `WAHA_URL` kosong.
```bash
SENDER_ADDR=:18081 SENDER_DB=$S/run/demo.db ADMIN_PASS=demo123 SMTP_PORT=1 WA_MIN_DELAY_SEC=1 WA_MAX_DELAY_SEC=2 \
  nohup $S/run/sender > $S/run/server.log 2>&1 & echo $! > $S/run/pid
sleep 2
K=$(grep -o 'sk_[0-9a-f]*' $S/run/server.log | head -1)   # API key pertama hanya tampil di log sekali
for i in 1 2 3; do curl -s -X POST localhost:18081/api/v1/messages -H "X-Api-Key: $K" -H 'Content-Type: application/json' \
  -d "{\"channels\":[\"wa\",\"email\"],\"subject\":\"Tes $i\",\"body\":\"Halo\",\"recipients\":[{\"name\":\"A\",\"phone\":\"0812345678$i\",\"email\":\"a$i@contoh.id\"}]}"; done
sleep 6
PW_DIR=$S/pw LD_LIBRARY_PATH=$S/alsa/ex/usr/lib/x86_64-linux-gnu \
  node .claude/skills/run-sender/driver.mjs http://localhost:18081 admin demo123 Layanan $S/run/layanan.png
kill $(cat $S/run/pid)
```
Argumen driver: `<url> <user> <pass> <tab> <out.png>`; tab = teks menu (`Layanan`, `Riwayat`, `Template`, `API Key`). Lihat screenshot dengan Read. Endpoint UI butuh sesi login (tanpa cookie → 401); untuk API pakai header `X-Api-Key`.

## Run (jalur manusia)
`make run` (build + `./bin/sender` di `:8080`, admin/admin) atau `make dev`. Tidak berguna headless.

## Test
`go test ./...`

## Gotchas
- UI di-embed: mengubah `web/ui/*` tidak terlihat sebelum `npm run build` lalu `go build` ulang.
- `chrome-headless-shell` gagal launch dengan "Target page, context or browser has been closed" bila `libasound.so.2` hilang (cek `ldd ... | grep "not found"`).
- API key `default` dibuat sekali per database dan hanya muncul di log; DB baru = key baru.
- "Antrean tertua" kosong (—) jika item masih menunggu jadwal retry (`next_attempt_at` di masa depan) — perilaku `QueueStats`, bukan bug.

## Troubleshooting
- `401` pada `/api/ui/*` dengan curl → butuh cookie sesi; login via `POST /api/ui/login` (`{"username","password"}`) dengan `-c cookiejar`.
