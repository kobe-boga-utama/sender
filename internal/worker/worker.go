// Package worker: worker per channel (WA, Email) yang mengklaim outbox, membatasi laju, dan me-retry.
package worker

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"sender/internal/config"
	"sender/internal/provider"
	"sender/internal/store"
	"sender/internal/validate"
)

type Worker struct {
	cfg   config.Config
	st    *store.Store
	log   *slog.Logger
	wa    provider.Sender
	email provider.Sender

	// status sesi WA terakhir (untuk /healthz dan gate pengiriman)
	waStatus atomic.Value // string: status sesi bawaan

	mu       sync.RWMutex
	sessions map[string]string // nama sesi WAHA -> status terakhir
}

func New(cfg config.Config, st *store.Store, wa, email provider.Sender, log *slog.Logger) *Worker {
	w := &Worker{cfg: cfg, st: st, wa: wa, email: email, log: log, sessions: map[string]string{}}
	w.waStatus.Store("UNKNOWN")
	return w
}

func (w *Worker) WAStatus() string { return w.waStatus.Load().(string) }

// Run memulai semua worker dan blok sampai ctx selesai.
func (w *Worker) Run(ctx context.Context) {
	var wg sync.WaitGroup
	start := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }

	start(func() { w.watchSession(ctx) })
	start(func() { w.loop(ctx, "wa", w.wa, nil, w.waPace, w.workingSessions) })

	tick := time.NewTicker(time.Second / time.Duration(max(1, w.cfg.EmailRate)))
	defer tick.Stop()
	for i := 0; i < max(1, w.cfg.EmailWorkers); i++ {
		start(func() {
			w.loop(ctx, "email", w.email, nil, func(ctx context.Context) { sleep(ctx, 0) }, nil, tick.C)
		})
	}
	start(func() { w.purgeLoop(ctx) })
	start(func() { w.retentionLoop(ctx) })
	start(func() { w.groupSyncLoop(ctx) })
	cb := newCallbackClient(w.cfg.CallbackTimeout, w.cfg.CallbackBlockPrivate)
	for i := 0; i < max(1, w.cfg.CallbackWorkers); i++ {
		start(func() { w.callbackLoop(ctx, cb) })
	}
	wg.Wait()
}

// watchSession memeriksa semua sesi WAHA yang dipakai (bawaan + yang punya antrean).
// Sesi yang bukan WORKING dilewati worker WA tanpa menghambat sesi lain (FR-18).
func (w *Worker) watchSession(ctx context.Context) {
	chk, ok := w.wa.(provider.SessionChecker)
	for ctx.Err() == nil {
		if ok {
			names := map[string]bool{w.cfg.WahaSession: true}
			if pend, err := w.st.PendingSessions(ctx); err == nil {
				for _, n := range pend {
					if n != "" {
						names[n] = true
					}
				}
			}
			next := make(map[string]string, len(names))
			for n := range names {
				c, cancel := context.WithTimeout(ctx, 10*time.Second)
				st, err := chk.SessionStatus(c, n)
				cancel()
				if err != nil {
					st = "UNREACHABLE"
				}
				next[n] = st
			}
			w.mu.Lock()
			for n, st := range next {
				if prev := w.sessions[n]; prev != st {
					w.log.Warn("sesi WAHA berubah", "session", n, "from", prev, "to", st)
				}
			}
			w.sessions = next
			w.mu.Unlock()
			w.waStatus.Store(next[w.cfg.WahaSession])
		}
		sleep(ctx, 15*time.Second)
	}
}

// workingSessions: sesi yang boleh diambil antreannya: status WORKING dan belum mencapai
// batas harian (WA_DAILY_LIMIT berlaku per sesi). Non-nil walau kosong.
func (w *Worker) workingSessions() []string {
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	sent, err := w.st.SentBySession(context.Background(), "wa", day)
	if err != nil {
		return []string{}
	}
	limit := w.st.WADailyLimit(context.Background(), w.cfg.WADailyLimit)
	count := func(n string) int {
		c := sent[n]
		if n == w.cfg.WahaSession {
			c += sent[""] // delivery lama tanpa sesi tercatat = sesi bawaan
		}
		return c
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := []string{}
	for n, st := range w.sessions {
		if st != "WORKING" || count(n) >= limit {
			continue
		}
		out = append(out, n)
		if n == w.cfg.WahaSession {
			out = append(out, "")
		}
	}
	return out
}

// waPace: jeda acak antar pesan WA agar nomor tidak terdeteksi spam.
func (w *Worker) waPace(ctx context.Context) {
	lo, hi := w.cfg.WAMinDelay, w.cfg.WAMaxDelay
	if hi <= lo {
		sleep(ctx, lo)
		return
	}
	sleep(ctx, lo+time.Duration(rand.Int63n(int64(hi-lo))))
}

func (w *Worker) loop(ctx context.Context, channel string, s provider.Sender, gate func(context.Context) bool, pace func(context.Context), sessions func() []string, throttle ...<-chan time.Time) {
	for ctx.Err() == nil {
		if gate != nil && !gate(ctx) {
			sleep(ctx, 5*time.Second)
			continue
		}
		if len(throttle) > 0 {
			select {
			case <-throttle[0]:
			case <-ctx.Done():
				return
			}
		}
		var allowed []string
		if sessions != nil {
			allowed = sessions()
		}
		d, err := w.st.Claim(ctx, channel, 2*time.Minute, allowed)
		if err != nil {
			w.log.Error("claim gagal", "channel", channel, "err", err)
			sleep(ctx, 2*time.Second)
			continue
		}
		if d == nil {
			sleep(ctx, time.Second)
			continue
		}
		w.process(ctx, s, d)
		pace(ctx)
	}
}

func (w *Worker) process(ctx context.Context, s provider.Sender, d *store.Delivery) {
	log := w.log.With("delivery", d.ID, "channel", d.Channel, "to", validate.Mask(d.Address), "attempt", d.AttemptCount)
	if w.st.OptedOut(ctx, d.Channel, d.Address) {
		_ = w.st.MarkSkipped(ctx, d, "opted_out")
		log.Info("dilewati: opt-out")
		return
	}
	// klaim kedaluwarsa setelah kirim sukses tapi sebelum tercatat: jangan kirim ulang
	if d.ProviderMessageID != "" {
		_ = w.st.MarkSent(ctx, d, d.ProviderMessageID)
		return
	}
	timeout := 30 * time.Second
	if err := w.attachFiles(ctx, d); err != nil {
		log.Error("gagal membaca lampiran", "err", err)
		_ = w.st.MarkRetry(ctx, d, "gagal membaca lampiran: "+err.Error(), time.Now().Add(Backoff(d.AttemptCount)))
		return
	} else if len(d.Files) > 0 {
		timeout = SendTimeout(d.Files)
		_ = w.st.ExtendLock(ctx, d.ID, timeout+time.Minute) // klaim jangan kedaluwarsa saat file besar masih dikirim
	}
	sc, cancel := context.WithTimeout(ctx, timeout)
	pid, err := s.Send(sc, d)
	cancel()
	if err == nil {
		if err := w.st.MarkSent(ctx, d, pid); err != nil {
			log.Error("gagal mencatat sent", "err", err)
		}
		w.st.AddEvent(ctx, d.ID, "sent", pid)
		log.Info("terkirim", "provider_id", pid)
		return
	}
	var se *provider.SendError
	perm := errors.As(err, &se) && se.Permanent
	w.st.AddEvent(ctx, d.ID, "error", err.Error())
	if perm && se.Bounce {
		// alamat ditolak server penerima (mis. 550 5.1.1): hard bounce, alamat otomatis opt-out
		if err := w.st.MarkBounced(ctx, d, err.Error()); err != nil {
			log.Error("gagal mencatat bounce", "err", err)
		}
		w.st.Audit(ctx, "system", "system", "optout.bounce", validate.Mask(d.Address), map[string]string{"delivery_id": d.ID, "error": err.Error()}, "")
		log.Warn("hard bounce, alamat di-opt-out", "err", err)
		return
	}
	if perm || d.AttemptCount >= w.cfg.MaxAttempts {
		_ = w.st.MarkFailed(ctx, d, err.Error())
		log.Warn("gagal", "permanent", perm, "err", err)
		return
	}
	_ = w.st.MarkRetry(ctx, d, err.Error(), time.Now().Add(Backoff(d.AttemptCount)))
	log.Warn("gagal sementara, dijadwalkan ulang", "err", err)
}

// attachFiles memuat lampiran broadcast ke delivery beserta cara mengakses isinya.
func (w *Worker) attachFiles(ctx context.Context, d *store.Delivery) error {
	files, err := w.st.MessageFiles(ctx, d.MessageID)
	if err != nil || len(files) == 0 {
		return err
	}
	d.Files = files
	d.FilePath = func(f store.File) string { return w.st.BlobPath(&f) }
	if d.Channel == "wa" && w.cfg.WAFileAsLink {
		// file di atas batas WA dikirim sebagai link unduhan di isi pesan
		d.Files = nil
		for _, f := range files {
			if f.Size > w.cfg.WAMaxFileBytes {
				d.Links = append(d.Links, f)
			} else {
				d.Files = append(d.Files, f)
			}
		}
		if len(d.Links) > 0 {
			exp := time.Now().Add(w.cfg.FileLinkTTL)
			d.LinkURL = func(f store.File) string {
				return provider.SignFileURL(w.cfg.PublicURL, w.cfg.SessionSecret, f.ID, exp)
			}
		}
	}
	if d.Channel == "wa" && w.cfg.WahaURL != "" {
		exp := time.Now().Add(SendTimeout(d.Files) + 6*time.Hour)
		d.FileURL = func(f store.File) string {
			return provider.SignFileURL(w.cfg.FileBaseURL, w.cfg.SessionSecret, f.ID, exp)
		}
	}
	d.OnPart = func(n int) { _ = w.st.SetPartsSent(ctx, d.ID, n) }
	return nil
}

// SendTimeout: batas waktu kirim sesuai total ukuran lampiran (asumsi upload ≥ 128 KiB/detik).
func SendTimeout(files []store.File) time.Duration {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	return 60*time.Second + time.Duration(total/(128<<10))*time.Second
}

// Backoff eksponensial: 30s, 1m, 2m, 4m, ... (+ jitter hingga 10%).
func Backoff(attempt int) time.Duration {
	d := 30 * time.Second << max(0, attempt-1)
	return d + time.Duration(rand.Int63n(int64(d)/10+1))
}

func (w *Worker) purgeLoop(ctx context.Context) {
	var last time.Time
	for ctx.Err() == nil {
		if time.Since(last) >= 24*time.Hour {
			if err := w.st.Purge(ctx); err != nil {
				w.log.Error("purge", "err", err)
			}
			last = time.Now()
		}
		if w.cfg.AuditTTL > 0 {
			if n, err := w.st.PurgeAudit(ctx, time.Now().Add(-w.cfg.AuditTTL)); err != nil {
				w.log.Error("purge audit", "err", err)
			} else if n > 0 {
				w.log.Info("audit log lama dihapus", "n", n)
			}
		}
		// lampiran yang diunggah tapi tidak pernah dipakai broadcast
		if n, err := w.st.PurgeFiles(ctx, w.cfg.FileTTL); err != nil {
			w.log.Error("purge files", "err", err)
		} else if n > 0 {
			w.log.Info("lampiran tak terpakai dihapus", "n", n)
		}
		sleep(ctx, time.Hour)
	}
}

// retentionLoop: worker retensi riwayat. Menghapus broadcast yang sudah selesai dan lebih tua dari
// MESSAGE_TTL_DAYS (beserta delivery, event, dan lampiran yang tidak dipakai lagi), tiap RETENTION_INTERVAL_MIN.
func (w *Worker) retentionLoop(ctx context.Context) {
	if w.cfg.MessageTTL <= 0 {
		w.log.Info("retensi riwayat nonaktif (MESSAGE_TTL_DAYS=0)")
		return
	}
	w.log.Info("retensi riwayat aktif", "ttl_days", int(w.cfg.MessageTTL.Hours()/24), "interval", w.cfg.RetentionInterval.String())
	for ctx.Err() == nil {
		n, err := w.st.PurgeMessages(ctx, time.Now().Add(-w.cfg.MessageTTL), 500)
		if err != nil {
			w.log.Error("retensi riwayat", "err", err)
		}
		if n > 0 {
			w.log.Info("riwayat lama dihapus", "broadcast", n, "lebih_tua_dari", w.cfg.MessageTTL.String())
			// lampiran yang kini tidak dipakai broadcast mana pun ikut dibersihkan
			if f, err := w.st.PurgeFiles(ctx, w.cfg.FileTTL); err == nil && f > 0 {
				w.log.Info("lampiran riwayat lama dihapus", "n", f)
			}
		}
		sleep(ctx, w.cfg.RetentionInterval)
	}
}

// groupSyncLoop: tiap WA_GROUP_SYNC_MIN menit, daftar grup setiap sesi WORKING diambil dari WAHA
// dan disimpan di SQLite; klien yang membaca grup cukup membaca cache ini.
func (w *Worker) groupSyncLoop(ctx context.Context) {
	src, ok := w.wa.(provider.GroupSource)
	lister, ok2 := w.wa.(provider.SessionLister)
	if !ok || !ok2 || w.cfg.WAGroupSync <= 0 {
		w.log.Info("sync grup WA berkala nonaktif")
		return
	}
	sleep(ctx, 10*time.Second) // beri waktu sesi WAHA siap setelah start
	for ctx.Err() == nil {
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		sessions, err := lister.Sessions(c)
		cancel()
		if err != nil {
			w.log.Warn("sync grup: daftar sesi gagal", "err", err)
		}
		for _, s := range sessions {
			if s.Status != "WORKING" || ctx.Err() != nil {
				continue
			}
			c, cancel := context.WithTimeout(ctx, 2*time.Minute)
			n, err := provider.SyncGroups(c, src, w.st, s.Name)
			cancel()
			if err != nil {
				w.log.Warn("sync grup gagal", "session", s.Name, "err", err)
			} else {
				w.log.Debug("sync grup", "session", s.Name, "groups", n)
			}
		}
		sleep(ctx, w.cfg.WAGroupSync)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}
