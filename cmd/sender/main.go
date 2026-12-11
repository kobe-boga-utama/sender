// Command sender: producer API + worker WA/Email untuk broadcast notification.
//
//	sender [all|producer|worker]   (default: all)
//	sender apikey create <nama>    buat API key baru (key tampil sekali)
//	sender apikey list [--all]     daftar API key (--all: termasuk yang di-revoke)
//	sender apikey revoke <id|nama> cabut API key
//	sender reset                   hapus semua message & antrean (API key, opt-out tetap)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
	_ "time/tzdata"

	"sender/internal/api"
	"sender/internal/config"
	"sender/internal/provider"
	"sender/internal/store"
	"sender/internal/worker"
	"sender/web"
)

// version diisi saat build rilis: go build -ldflags "-X main.version=v1.0.0"
var version = "dev"

func main() {
	cmd := "all"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "version" || cmd == "--version" || cmd == "-v" {
		fmt.Println("sender", version)
		return
	}
	loadDotEnv(".env")
	cfg := config.Load()
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	st, err := store.Open(cfg.DBPath)
	if err == nil && cfg.FilesDir != "" {
		st.FilesDir = cfg.FilesDir
	}
	if err != nil {
		log.Error("buka database", "err", err)
		os.Exit(1)
	}
	if cfg.APIKeySecret != "" {
		st.SetKeySecret(cfg.APIKeySecret)
	} else {
		st.SetKeySecret(cfg.SessionSecret)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "apikey":
		os.Exit(apikeyCmd(ctx, st, os.Args[2:]))
	case "seed":
		os.Exit(seedCmd(ctx, st, os.Args[2:]))
	case "reset":
		n, err := st.Reset(ctx)
		if err != nil {
			log.Error("reset", "err", err)
			os.Exit(1)
		}
		fmt.Printf("reset selesai: %d message dihapus beserta delivery & event-nya\n", n)
	case "all", "producer", "worker":
		log.Info("sender", "version", version, "mode", cmd)
		runServices(ctx, cmd, cfg, st, log)
	default:
		fmt.Fprintln(os.Stderr, "perintah tidak dikenal:", cmd)
		os.Exit(2)
	}
}

func runServices(ctx context.Context, cmd string, cfg config.Config, st *store.Store, log *slog.Logger) {
	smtp := provider.NewSMTP(cfg)
	var wa provider.Sender
	var wahaClient *provider.Waha
	if cfg.WahaURL == "" {
		log.Warn("WAHA_URL kosong: WA memakai MOCK (tidak benar-benar mengirim)")
		wa = &provider.Mock{Session: cfg.WahaSession, Ack: func(id, status string) { _, _ = st.Ack(context.Background(), id, status, `{"mock":true}`) }}
	} else {
		wahaClient = provider.NewWaha(cfg)
		wa = wahaClient
	}
	w := worker.New(cfg, st, wa, smtp, log)
	done := make(chan struct{}, 2)

	if cmd == "all" || cmd == "worker" {
		go func() { w.Run(ctx); done <- struct{}{} }()
		log.Info("worker berjalan", "smtp", cfg.SMTPHost+":"+cfg.SMTPPort)
	}
	if cmd == "all" || cmd == "producer" {
		if k, ok, err := st.EnsureFirstAPIKey(ctx); err != nil {
			log.Error("gagal menyiapkan API key pertama", "err", err)
		} else if ok {
			log.Warn("API key pertama dibuat (simpan, hanya tampil sekali)", "name", "default", "key", k)
		}
		var h api.Health
		if cmd == "all" {
			h = w
		}
		srv := &http.Server{Addr: cfg.Addr, Handler: api.New(cfg, st, smtp, wahaClient, h, web.FS(), log).Handler(), ReadHeaderTimeout: 10 * time.Second}
		go func() {
			<-ctx.Done()
			c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = srv.Shutdown(c)
		}()
		log.Info("producer berjalan", "addr", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	} else {
		<-ctx.Done()
	}
	if cmd != "producer" {
		<-done
	}
}

// loadDotEnv membaca KEY=VALUE dari file; variabel yang sudah ada di environment tidak ditimpa.
func loadDotEnv(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if k, v, ok := strings.Cut(l, "="); ok && l[0] != '#' {
			k = strings.TrimSpace(k)
			if _, set := os.LookupEnv(k); !set {
				_ = os.Setenv(k, dotEnvValue(v))
			}
		}
	}
}

// dotEnvValue: nilai berkutip diambil utuh ("a # b"); tanpa kutip, komentar " # …" di akhir baris dibuang.
func dotEnvValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
		if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
			return v[1 : end+1]
		}
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = v[:i]
	} else if i := strings.Index(v, "\t#"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

const apikeyUsage = `pemakaian:
  sender apikey create <nama>
  sender apikey list
  sender apikey revoke <id|nama>   (key langsung dihapus permanen)`

func apikeyCmd(ctx context.Context, st *store.Store, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, apikeyUsage)
		return 2
	}
	switch sub, rest := args[0], args[1:]; {
	case sub == "list":
		keys, err := st.ListAPIKeys(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "gagal:", err)
			return 1
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAMA\tPREFIX\tDIBUAT\tTERAKHIR DIPAKAI\tSTATUS")
		for _, k := range keys {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", k.ID, k.Name, dash(k.Prefix), k.CreatedAt, dash(k.LastUsedAt), "aktif")
		}
		tw.Flush()
		return 0
	case sub == "revoke" && len(rest) == 1:
		k, err := st.RevokeAPIKey(ctx, rest[0])
		if errors.Is(err, store.ErrNotFound) {
			fmt.Fprintln(os.Stderr, "API key aktif tidak ditemukan:", rest[0])
			return 1
		} else if err != nil {
			fmt.Fprintln(os.Stderr, "gagal:", err)
			return 1
		}
		fmt.Printf("API key %q (%s) dicabut & dihapus\n", k.Name, k.ID)
		return 0
	case sub == "create" && len(rest) == 1, sub != "list" && sub != "revoke" && sub != "create" && len(rest) == 0:
		name := args[len(args)-1] // "apikey <nama>" lama tetap didukung
		key, _, err := st.CreateAPIKey(ctx, name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "gagal:", err)
			return 1
		}
		fmt.Println(key)
		return 0
	}
	fmt.Fprintln(os.Stderr, apikeyUsage)
	return 2
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// seedCmd: `sender seed [--tz Asia/Jakarta]` mengisi data demo 24 jam terakhir (zona waktu mengatur bentuk kurva);
// `sender seed clear` menghapusnya lagi. Hanya data bertanda source='seed' yang disentuh.
func seedCmd(ctx context.Context, st *store.Store, args []string) int {
	if len(args) > 0 && args[0] == "clear" {
		n, err := st.ClearSeed(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "seed clear:", err)
			return 1
		}
		fmt.Printf("%d message demo dihapus\n", n)
		return 0
	}
	loc := time.Local
	if len(args) == 2 && args[0] == "--tz" {
		l, err := time.LoadLocation(args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, "seed: zona waktu tidak dikenal:", args[1])
			return 2
		}
		loc = l
	}
	m, d, err := st.SeedDemo(ctx, time.Now(), loc)
	if err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		return 1
	}
	fmt.Printf("seed selesai: %d message, %d delivery (status akhir saja; tidak ada yang dikirim)\n", m, d)
	return 0
}
