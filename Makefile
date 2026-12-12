.PHONY: ui build run dev dev-down dev-logs dev-tunnel-url test reset docker-build docker-up docker-down docker-logs docker-reset \
        seed seed-clear docker-seed docker-seed-clear apikey apikey-list apikey-revoke docker-apikey docker-apikey-list docker-apikey-revoke
ui:    ; cd web && npm install && npm run build
build: ui ; go build -o bin/sender ./cmd/sender
run:   build ; ./bin/sender

# Dev di kontainer dengan hot reload, terpisah dari stack produksi (docker-compose.dev.yml, project sender-dev).
#   UI http://localhost:5173 (Vite HMR), API http://localhost:8081; producer/worker dibangun ulang saat *.go berubah.
#   Ctrl+C hanya berhenti mengikuti log; kontainer tetap jalan. Hentikan dengan `make dev-down`.
DEV_COMPOSE = docker compose -f docker-compose.dev.yml
dev:      ; $(DEV_COMPOSE) up -d --build && $(DEV_COMPOSE) logs -f --tail=30 producer worker ui
# dev-down: semua profil (dev-tunnel, quick-tunnel), supaya kontainer dari profil yang sudah dimatikan tetap ikut dihapus
dev-down: ; $(DEV_COMPOSE) --profile '*' down --remove-orphans
dev-logs: ; $(DEV_COMPOSE) logs -f --tail=100
# URL Quick Tunnel yang aktif; gagal dengan pesan bila kontainernya tidak jalan atau URL belum muncul
dev-tunnel-url: ; @[ "$$(docker inspect -f '{{.State.Running}}' sender-dev-cloudflared-quick 2>/dev/null)" = true ] \
	  || { echo "Quick Tunnel tidak jalan: isi COMPOSE_PROFILES=quick-tunnel di .env lalu make dev" >&2; exit 1; }; \
	url=$$(docker logs sender-dev-cloudflared-quick 2>&1 | grep -o 'https://[a-z0-9-]*\.trycloudflare\.com' | tail -1); \
	[ -n "$$url" ] || { echo "URL belum muncul di log; coba lagi sebentar atau: docker restart sender-dev-cloudflared-quick" >&2; exit 1; }; \
	echo "$$url"
test:  ; go test ./cmd/... ./internal/... ./web   # bukan ./...: web/node_modules berisi paket Go

# docker compose (butuh .env)
docker-build: ; docker compose build
docker-up:    ; docker compose up -d --build
docker-down:  ; docker compose --profile '*' down --remove-orphans
docker-logs:  ; docker compose logs -f --tail=100
reset:        ; go run ./cmd/sender reset
docker-reset: ; docker compose exec worker sender reset

# Data demo statistik dashboard (24 jam terakhir; SEED_TZ = zona waktu untuk bentuk kurva; hanya status akhir, tidak ada yang dikirim).
# `seed` aman diulang; `seed-clear` hanya menghapus data bertanda source='seed'.
SEED_TZ ?= Asia/Jakarta
seed:               ; go run ./cmd/sender seed --tz $(SEED_TZ)
seed-clear:         ; go run ./cmd/sender seed clear
docker-seed:        ; docker compose exec -T worker sender seed --tz $(SEED_TZ)
docker-seed-clear:  ; docker compose exec -T worker sender seed clear

# API key — key baru hanya tampil sekali, simpan segera.
#   make apikey NAME=crm            make docker-apikey NAME=crm
#   make apikey-list                make docker-apikey-list
#   make apikey-revoke KEY=crm      make docker-apikey-revoke KEY=crm   (KEY = nama atau id)
SENDER_LOCAL  = go run ./cmd/sender
SENDER_DOCKER = docker compose exec -T producer sender
# hanya terima dari command line (env NAME sering sudah terisi, mis. oleh VS Code)
need-%: ; @test "$(origin $*)" = "command line" -a -n "$($*)" || { echo "wajib: make $(MAKECMDGOALS) $*=..."; exit 2; }

apikey:               need-NAME ; @$(SENDER_LOCAL) apikey create "$(NAME)"
apikey-list:          ; @$(SENDER_LOCAL) apikey list
apikey-revoke:        need-KEY  ; @$(SENDER_LOCAL) apikey revoke "$(KEY)"
docker-apikey:        need-NAME ; @$(SENDER_DOCKER) apikey create "$(NAME)"
docker-apikey-list:   ; @$(SENDER_DOCKER) apikey list
docker-apikey-revoke: need-KEY  ; @$(SENDER_DOCKER) apikey revoke "$(KEY)"
